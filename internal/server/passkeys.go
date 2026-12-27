package server

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Passkeys (WebAuthn): sign in with a fingerprint, a face or the PIN of a phone or PC instead of a password and a code.
// The device must have checked its owner (user verification), so a passkey counts as both steps.

// Passkey is one registered passkey of a console user.
type Passkey struct {
	ID       string    `json:"id"`   // base64url, chosen by the device
	Name     string    `json:"name"` // chosen by the user
	Key      []byte    `json:"key"`  // public key, PKIX
	Alg      int64     `json:"alg"`
	RP       string    `json:"rp"` // the address of the console it belongs to
	Count    uint32    `json:"count"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
}

const (
	algES256 = -7
	algEdDSA = -8
	algRS256 = -257

	maxPasskeys  = 20
	challengeTTL = 5 * time.Minute

	flagPresent  = 0x01
	flagVerified = 0x04
	flagKeyData  = 0x40
)

// challenges hands out signed, short-lived challenges. Nothing is kept for one until it has been used, so asking for
// many of them costs the server nothing.
type challenges struct {
	key  [32]byte
	mu   sync.Mutex
	used map[string]time.Time
}

func newChallenges() *challenges {
	c := &challenges{used: map[string]time.Time{}}
	_, _ = rand.Read(c.key[:])
	return c
}

func (c *challenges) mac(b []byte, purpose string) []byte {
	m := hmac.New(sha256.New, c.key[:])
	m.Write(b)
	m.Write([]byte(purpose))
	return m.Sum(nil)
}

// issue returns a challenge that is good for one purpose.
func (c *challenges) issue(purpose string, now time.Time) string {
	b := make([]byte, 24, 56)
	_, _ = rand.Read(b[:16])
	binary.BigEndian.PutUint64(b[16:], uint64(now.Add(challengeTTL).Unix()))
	return base64.RawURLEncoding.EncodeToString(append(b, c.mac(b, purpose)...))
}

func (c *challenges) valid(ch, purpose string, now time.Time) bool {
	b, err := base64.RawURLEncoding.DecodeString(ch)
	if err != nil || len(b) != 56 || !hmac.Equal(b[24:], c.mac(b[:24:24], purpose)) {
		return false
	}
	return now.Unix() <= int64(binary.BigEndian.Uint64(b[16:24]))
}

// use marks a valid challenge as used; it returns false when it already was.
func (c *challenges) use(ch string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, t := range c.used {
		if now.After(t) {
			delete(c.used, k)
		}
	}
	if _, seen := c.used[ch]; seen {
		return false
	}
	c.used[ch] = now.Add(2 * challengeTTL)
	return true
}

// ---- reading what the browser sends ----

// cborItem reads one CBOR value and returns what follows it. It knows the few kinds that passkeys use: integers
// (int64), byte strings ([]byte), text (string), lists ([]any), maps (map[any]any) and simple values.
func cborItem(b []byte, depth int) (any, []byte, error) {
	bad := errors.New("the passkey data is damaged")
	if len(b) == 0 || depth > 8 {
		return nil, nil, bad
	}
	major, info := b[0]>>5, b[0]&31
	b = b[1:]
	var n uint64
	switch {
	case info < 24:
		n = uint64(info)
	case info <= 27:
		size := 1 << (info - 24)
		if len(b) < size {
			return nil, nil, bad
		}
		for _, x := range b[:size] {
			n = n<<8 | uint64(x)
		}
		b = b[size:]
	default:
		return nil, nil, bad
	}
	if major != 7 && n > 1<<31 {
		return nil, nil, bad
	}
	switch major {
	case 0:
		return int64(n), b, nil
	case 1:
		return -1 - int64(n), b, nil
	case 2, 3:
		if n > uint64(len(b)) {
			return nil, nil, bad
		}
		if major == 3 {
			return string(b[:n]), b[n:], nil
		}
		return b[:n:n], b[n:], nil
	case 4:
		var out []any
		for range n {
			v, rest, err := cborItem(b, depth+1)
			if err != nil {
				return nil, nil, err
			}
			out, b = append(out, v), rest
		}
		return out, b, nil
	case 5:
		out := map[any]any{}
		for range n {
			k, rest, err := cborItem(b, depth+1)
			if err != nil {
				return nil, nil, err
			}
			switch k.(type) {
			case int64, string:
			default:
				return nil, nil, bad
			}
			v, rest, err := cborItem(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			out[k], b = v, rest
		}
		return out, b, nil
	case 7:
		return nil, b, nil
	}
	return nil, nil, bad
}

// coseKey turns the public key of a passkey into the usual form.
func coseKey(b []byte) (pkix []byte, alg int64, err error) {
	v, _, err := cborItem(b, 0)
	if err != nil {
		return nil, 0, err
	}
	m, _ := v.(map[any]any)
	num := func(k int64) int64 { n, _ := m[k].(int64); return n }
	raw := func(k int64) []byte { x, _ := m[k].([]byte); return x }
	unsupported := errors.New("this kind of passkey is not supported")
	alg = num(3)
	var pub any
	switch alg {
	case algES256:
		x, y := raw(-2), raw(-3)
		if num(1) != 2 || num(-1) != 1 || len(x) != 32 || len(y) != 32 {
			return nil, 0, unsupported
		}
		k, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...)) // also checks that it is on the curve
		if err != nil {
			return nil, 0, unsupported
		}
		pub = k
	case algEdDSA:
		x := raw(-2)
		if num(1) != 1 || num(-1) != 6 || len(x) != ed25519.PublicKeySize {
			return nil, 0, unsupported
		}
		pub = ed25519.PublicKey(x)
	case algRS256:
		n, e := raw(-1), raw(-2)
		if num(1) != 3 || len(n) < 256 || len(n) > 1024 || len(e) == 0 || len(e) > 4 {
			return nil, 0, unsupported
		}
		pub = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	default:
		return nil, 0, unsupported
	}
	pkix, err = x509.MarshalPKIXPublicKey(pub)
	return pkix, alg, err
}

func (p *Passkey) verify(msg, sig []byte) bool {
	k, err := x509.ParsePKIXPublicKey(p.Key)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(msg)
	switch pub := k.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(pub, sum[:], sig)
	case ed25519.PublicKey:
		return ed25519.Verify(pub, msg, sig)
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) == nil
	}
	return false
}

// authData is what the device signs.
type authData struct {
	flags byte
	count uint32
	rest  []byte
}

func parseAuthData(b []byte, rp string) (authData, error) {
	want := sha256.Sum256([]byte(rp))
	if len(b) < 37 || !bytes.Equal(b[:32], want[:]) {
		return authData{}, errors.New("this passkey belongs to another address")
	}
	a := authData{flags: b[32], count: binary.BigEndian.Uint32(b[33:37]), rest: b[37:]}
	if a.flags&flagPresent == 0 || a.flags&flagVerified == 0 {
		return a, errors.New("the device did not check that it is you; set up a screen lock, fingerprint or PIN on it")
	}
	return a, nil
}

// clientData checks what the browser says it was asked, and by which page. It returns the challenge.
func clientData(b []byte, typ, rp string, dev bool) (string, error) {
	var c struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
	}
	if json.Unmarshal(b, &c) != nil || c.Type != typ || c.CrossOrigin {
		return "", errors.New("the passkey data is damaged")
	}
	u, err := url.Parse(c.Origin)
	if err != nil || !strings.EqualFold(u.Hostname(), rp) || u.Scheme != "https" && !dev {
		return "", errors.New("the passkey was used on another address")
	}
	return c.Challenge, nil
}

// rpOf returns the name that passkeys of this console are tied to, or "" when it is opened by IP address.
func rpOf(r *http.Request) string {
	h := r.Host
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if net.ParseIP(strings.Trim(h, "[]")) != nil {
		return ""
	}
	return h
}

func unb64(s string) []byte {
	b, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	return b
}

// ---- API ----

type passkeyView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	RP       string    `json:"rp"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
}

func (s *Server) handlePasskeys(w http.ResponseWriter, r *http.Request, sess *session) {
	out := []passkeyView{}
	if a := s.st.account(sess.User); a != nil {
		for _, p := range a.Passkeys {
			out = append(out, passkeyView{p.ID, p.Name, p.RP, p.Created, p.LastUsed})
		}
	}
	writeJSON(w, 200, map[string]any{"passkeys": out, "address": rpOf(r), "max": maxPasskeys})
}

// purposes tie a challenge to one use, and those of a signed-in user to that sign-in.
func regPurpose(sess *session) string  { return "register " + sess.CSRF }
func stepPurpose(sess *session) string { return "stepup " + sess.CSRF }

const loginPurpose = "login"

func (s *Server) handlePasskeyBegin(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) {
		return
	}
	rp := rpOf(r)
	if rp == "" {
		writeErr(w, 400, "passkeys need a real address: open the console by its name, not by an IP address")
		return
	}
	var handle, title string
	have := []string{}
	if err := s.st.mutAccount(sess.User, func(a *Admin) {
		if a.Handle == "" { // stays the same when the user is renamed
			a.Handle = randURL(24)
		}
		handle, title = a.Handle, a.FullName
		for _, p := range a.Passkeys {
			if p.RP == rp {
				have = append(have, p.ID)
			}
		}
	}); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if title == "" {
		title = sess.User
	}
	writeJSON(w, 200, map[string]any{"challenge": s.chal.issue(regPurpose(sess), time.Now()), "rpId": rp, "userId": handle, "user": sess.User, "displayName": title,
		"algs": []int{algES256, algEdDSA, algRS256}, "exclude": have})
}

func (s *Server) handlePasskeyAdd(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) {
		return
	}
	var req struct{ Name, ClientData, Attestation string }
	if !readJSON(w, r, &req) {
		return
	}
	p, ch, err := newPasskey(unb64(req.ClientData), unb64(req.Attestation), rpOf(r), s.cfg.Dev)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	now := time.Now().UTC()
	if !s.chal.valid(ch, regPurpose(sess), now) || !s.chal.use(ch, now) {
		writeErr(w, 400, "that took too long; try again")
		return
	}
	if p.Name = clip(cleanLine(strings.TrimSpace(req.Name)), 60); p.Name == "" {
		p.Name = "Passkey"
	}
	p.Created = now
	err = s.st.update(func(d *data) error {
		for _, a := range d.everyone() {
			for _, x := range a.Passkeys {
				if x.ID == p.ID {
					return errors.New("this passkey is already registered")
				}
			}
		}
		a := d.findUser(sess.User)
		if a == nil {
			return errors.New("no such user")
		}
		if len(a.Passkeys) >= maxPasskeys {
			return errors.New("you have the most passkeys allowed; remove one first")
		}
		a.Passkeys = append(append([]Passkey{}, a.Passkeys...), p)
		return nil
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.record(r, "passkey_added", "", p.Name)
	s.handlePasskeys(w, r, sess)
}

// newPasskey reads the answer of a device that made a new passkey.
func newPasskey(client, attestation []byte, rp string, dev bool) (Passkey, string, error) {
	bad := errors.New("the passkey data is damaged")
	if rp == "" {
		return Passkey{}, "", errors.New("passkeys need a real address")
	}
	ch, err := clientData(client, "webauthn.create", rp, dev)
	if err != nil {
		return Passkey{}, "", err
	}
	v, _, err := cborItem(attestation, 0)
	if err != nil {
		return Passkey{}, "", err
	}
	m, _ := v.(map[any]any)
	raw, _ := m["authData"].([]byte)
	ad, err := parseAuthData(raw, rp)
	if err != nil {
		return Passkey{}, "", err
	}
	// after the header: 16 bytes for the model, the length of the id, the id, the key
	if ad.flags&flagKeyData == 0 || len(ad.rest) < 18 {
		return Passkey{}, "", bad
	}
	n := int(binary.BigEndian.Uint16(ad.rest[16:18]))
	if n == 0 || n > 1023 || len(ad.rest) < 18+n {
		return Passkey{}, "", bad
	}
	key, alg, err := coseKey(ad.rest[18+n:])
	if err != nil {
		return Passkey{}, "", err
	}
	return Passkey{ID: base64.RawURLEncoding.EncodeToString(ad.rest[18 : 18+n]), Key: key, Alg: alg, RP: rp, Count: ad.count}, ch, nil
}

func (s *Server) handlePasskeyDelete(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) {
		return
	}
	id, name := r.PathValue("id"), ""
	_ = s.st.mutAccount(sess.User, func(a *Admin) {
		var keep []Passkey
		for _, p := range a.Passkeys {
			if p.ID == id {
				name = p.Name
			} else {
				keep = append(keep, p)
			}
		}
		a.Passkeys = keep
	})
	if name == "" {
		writeErr(w, 404, "no such passkey")
		return
	}
	s.record(r, "passkey_removed", "", name)
	s.handlePasskeys(w, r, sess)
}

type assertion struct{ ID, ClientData, AuthData, Signature, UserHandle string }

// checkAssertion verifies the answer of a passkey and returns the user it belongs to.
func (s *Server) checkAssertion(q assertion, purpose string) (*Admin, Passkey, error) {
	wrong := errors.New("this passkey is not known here")
	now := time.Now().UTC()
	client, ad, id := unb64(q.ClientData), unb64(q.AuthData), base64.RawURLEncoding.EncodeToString(unb64(q.ID))
	for _, a := range s.st.listUsers() {
		for _, p := range a.Passkeys {
			if p.ID != id {
				continue
			}
			ch, err := clientData(client, "webauthn.get", p.RP, s.cfg.Dev)
			if err != nil {
				return nil, p, err
			}
			if q.UserHandle != "" && strings.TrimRight(q.UserHandle, "=") != a.Handle {
				return nil, p, wrong
			}
			if !s.chal.valid(ch, purpose, now) {
				return nil, p, errors.New("that took too long; try again")
			}
			d, err := parseAuthData(ad, p.RP)
			if err != nil {
				return nil, p, err
			}
			sum := sha256.Sum256(client)
			if !p.verify(append(append([]byte{}, ad...), sum[:]...), unb64(q.Signature)) {
				return nil, p, wrong
			}
			if !s.chal.use(ch, now) {
				return nil, p, errors.New("that was already used; try again")
			}
			ok := false
			_ = s.st.mutAccount(a.User, func(x *Admin) {
				ks := append([]Passkey{}, x.Passkeys...)
				for i := range ks {
					// a counter that does not go up means that the key was copied; most passkeys always say 0
					if ks[i].ID == id && (d.count == 0 && ks[i].Count == 0 || d.count > ks[i].Count) {
						ks[i].Count, ks[i].LastUsed, ok = d.count, now, true
					}
				}
				x.Passkeys = ks
			})
			if !ok {
				return nil, p, wrong
			}
			return &a, p, nil
		}
	}
	return nil, Passkey{}, wrong
}

// handlePasskeyChallenge starts a sign-in. It says nothing about who has passkeys.
func (s *Server) handlePasskeyChallenge(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "bad origin")
		return
	}
	writeJSON(w, 200, map[string]any{"challenge": s.chal.issue(loginPurpose, time.Now()), "rpId": rpOf(r)})
}

func (s *Server) handlePasskeyLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "bad origin")
		return
	}
	if !s.loginIP.allowed(ip) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var req assertion
	if !readJSON(w, r, &req) {
		return
	}
	adm, p, err := s.checkAssertion(req, loginPurpose)
	if err != nil {
		s.loginIP.fail(ip)
		s.audit.add(AuditEntry{IP: ip, Action: "login_failed", Detail: "passkey"})
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.loginIP.reset(ip)
	token, sess := s.sess.create(ip, r.UserAgent(), adm.User, adm.Role)
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: token, Path: "/", HttpOnly: true,
		Secure: !s.cfg.Dev, SameSite: http.SameSiteStrictMode})
	s.audit.add(AuditEntry{User: adm.User, IP: ip, Action: "login", Detail: "passkey " + p.Name})
	writeJSON(w, 200, map[string]any{"user": adm.User, "role": roleName(adm.Role), "csrf": sess.CSRF})
}

// handlePasskeyStepUp confirms a sensitive action with a passkey: without a body it hands out the challenge, with one it
// checks the answer.
func (s *Server) handlePasskeyStepUp(w http.ResponseWriter, r *http.Request, sess *session) {
	ip := s.clientIP(r)
	if !s.loginIP.allowed(ip) || !s.loginAcct.allowed(s.acctKey(sess.User)) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var req assertion
	if !readJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		ids, rp := []string{}, rpOf(r)
		if a := s.st.account(sess.User); a != nil {
			for _, p := range a.Passkeys {
				if p.RP == rp {
					ids = append(ids, p.ID)
				}
			}
		}
		writeJSON(w, 200, map[string]any{"challenge": s.chal.issue(stepPurpose(sess), time.Now()), "rpId": rp, "allow": ids})
		return
	}
	adm, _, err := s.checkAssertion(req, stepPurpose(sess))
	if err == nil && adm.User != sess.User {
		err = errors.New("this passkey belongs to another user")
	}
	if err != nil {
		s.loginIP.fail(ip)
		s.loginAcct.fail(s.acctKey(sess.User))
		s.record(r, "stepup_failed", "", "passkey")
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.sess.grantStepUp(sess)
	s.record(r, "stepup", "", "passkey")
	writeJSON(w, 200, map[string]any{"stepUpUntil": sess.StepUpUntil})
}
