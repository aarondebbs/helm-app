package server

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A device that makes passkeys, as far as the server can see it.
type fakeKey struct {
	id    []byte
	rp    string
	cose  []byte
	sign  func(msg []byte) []byte
	flags byte
	count uint32
}

func cborBytes(b []byte) []byte {
	return append([]byte{0x59, byte(len(b) >> 8), byte(len(b))}, b...)
}

func ecKey(t *testing.T, rp string) *fakeKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pt, _ := k.PublicKey.Bytes()
	c := []byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 32} // {1:2, 3:-7, -1:1, -2:x
	c = append(append(append(c, pt[1:33]...), 0x22, 0x58, 32), pt[33:]...)
	id := make([]byte, 20)
	_, _ = rand.Read(id)
	return &fakeKey{id: id, rp: rp, cose: c, flags: flagPresent | flagVerified, sign: func(m []byte) []byte {
		h := sha256.Sum256(m)
		s, _ := ecdsa.SignASN1(rand.Reader, k, h[:])
		return s
	}}
}

func (k *fakeKey) client(typ, ch, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": ch, "origin": origin, "crossOrigin": false})
	return b
}

func (k *fakeKey) auth(extra []byte, flags byte) []byte {
	h := sha256.Sum256([]byte(k.rp))
	b := append(h[:], flags)
	b = binary.BigEndian.AppendUint32(b, k.count)
	return append(b, extra...)
}

func (k *fakeKey) attest() []byte {
	d := append(make([]byte, 16), byte(len(k.id)>>8), byte(len(k.id)))
	ad := k.auth(append(append(d, k.id...), k.cose...), k.flags|flagKeyData)
	out := []byte{0xa3, 0x63, 'f', 'm', 't', 0x64, 'n', 'o', 'n', 'e', 0x67, 'a', 't', 't', 'S', 't', 'm', 't', 0xa0, 0x68, 'a', 'u', 't', 'h', 'D', 'a', 't', 'a'}
	return append(out, cborBytes(ad)...)
}

func (k *fakeKey) answer(ch, origin, handle string) assertion {
	e := base64.RawURLEncoding.EncodeToString
	c, a := k.client("webauthn.get", ch, origin), k.auth(nil, k.flags)
	h := sha256.Sum256(c)
	return assertion{ID: e(k.id), ClientData: e(c), AuthData: e(a), Signature: e(k.sign(append(append([]byte{}, a...), h[:]...))), UserHandle: handle}
}

func TestPasskeySignIn(t *testing.T) {
	const rp, site = "helm.example.ts.net", "https://helm.example.ts.net"
	s := newTestServer(t)
	if _, err := s.st.SetAdmin("aaron", "Correct-Horse-9-Battery", ""); err != nil {
		t.Fatal(err)
	}
	k := ecKey(t, rp)
	now := time.Now()
	p, ch, err := newPasskey(k.client("webauthn.create", s.chal.issue("register x", now), site), k.attest(), rp, false)
	if err != nil || !s.chal.valid(ch, "register x", now) || p.Alg != algES256 {
		t.Fatalf("%v %+v", err, p)
	}
	_ = s.st.mutAccount("aaron", func(a *Admin) { a.Handle, a.Passkeys = randURL(24), []Passkey{p} })
	handle := s.st.account("aaron").Handle
	s.cfg.Dev = false
	login := func() string { return s.chal.issue(loginPurpose, now) }

	good := k.answer(login(), site, handle)
	if a, _, err := s.checkAssertion(good, loginPurpose); err != nil || a.User != "aaron" {
		t.Fatalf("a good passkey was refused: %v", err)
	}
	other := ecKey(t, rp)
	forged := ecKey(t, rp)
	forged.id = k.id
	tampered := k.answer(login(), site, handle)
	tampered.ClientData = base64.RawURLEncoding.EncodeToString(k.client("webauthn.get", login(), site))
	noUV := *k
	noUV.flags = flagPresent
	elsewhere := *k
	elsewhere.rp = "evil.example"
	expired := s.chal.issue(loginPurpose, now.Add(-challengeTTL-time.Minute))
	for name, q := range map[string]assertion{
		"used twice":            good,
		"unknown passkey":       other.answer(login(), site, handle),
		"wrong key, right id":   forged.answer(login(), site, handle),
		"changed afterwards":    tampered,
		"owner not checked":     noUV.answer(login(), site, handle),
		"another site's origin": k.answer(login(), "https://evil.example", handle),
		"look-alike origin":     k.answer(login(), "https://helm.example.ts.net.evil.example", handle),
		"not https":             k.answer(login(), "http://helm.example.ts.net", handle),
		"another address":       elsewhere.answer(login(), site, handle),
		"another user":          k.answer(login(), site, base64.RawURLEncoding.EncodeToString([]byte("someone"))),
		"expired":               k.answer(expired, site, handle),
		"made up challenge":     k.answer(base64.RawURLEncoding.EncodeToString(make([]byte, 56)), site, handle),
		"challenge for step-up": k.answer(s.chal.issue("stepup abc", now), site, handle),
		"empty":                 {},
	} {
		if _, _, err := s.checkAssertion(q, loginPurpose); err == nil {
			t.Errorf("accepted: %s", name)
		}
	}
	// a device that counts: going back means a copy
	k.count = 7
	if _, _, err := s.checkAssertion(k.answer(login(), site, handle), loginPurpose); err != nil {
		t.Fatal(err)
	}
	k.count = 6
	if _, _, err := s.checkAssertion(k.answer(login(), site, handle), loginPurpose); err == nil {
		t.Error("accepted a copied key")
	}
	// renaming the user keeps the passkey, losing the phone does not
	_ = s.st.mutAccount("aaron", func(a *Admin) { a.User = "boss" })
	k.count = 8
	if a, _, err := s.checkAssertion(k.answer(login(), site, handle), loginPurpose); err != nil || a.User != "boss" {
		t.Errorf("after renaming: %v", err)
	}
}

func TestPasskeyKinds(t *testing.T) {
	const rp = "helm.example"
	msg := []byte("hello")
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	ed := append([]byte{0xa4, 0x01, 0x01, 0x03, 0x27, 0x20, 0x06, 0x21, 0x58, 32}, pub...)
	pkix, alg, err := coseKey(ed)
	if err != nil || alg != algEdDSA || !(&Passkey{Key: pkix}).verify(msg, ed25519.Sign(priv, msg)) {
		t.Errorf("Ed25519: %v", err)
	}
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	rs := []byte{0xa4, 0x01, 0x03, 0x03, 0x39, 0x01, 0x00, 0x20} // {1:3, 3:-257, -1:n, -2:e}
	rs = append(append(rs, cborBytes(rk.N.Bytes())...), 0x21, 0x43, 1, 0, 1)
	if pkix, alg, err = coseKey(rs); err != nil || alg != algRS256 {
		t.Fatalf("RSA: %v", err)
	}
	h := sha256.Sum256(msg)
	sig, _ := rsa.SignPKCS1v15(rand.Reader, rk, 5, h[:])
	if !(&Passkey{Key: pkix}).verify(msg, sig) || (&Passkey{Key: pkix}).verify([]byte("other"), sig) {
		t.Error("RSA signature")
	}
	// a point that is not on the curve
	k := ecKey(t, rp)
	k.cose[12] ^= 1
	if _, _, err := coseKey(k.cose); err == nil {
		t.Error("accepted a bad key")
	}
	// rubbish must not crash
	good := ecKey(t, rp).attest()
	for i := range good {
		for _, b := range [][]byte{good[:i], append(append([]byte{}, good[:i]...), 0xff), append(append([]byte{}, good[:i]...), 0x9b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)} {
			_, _, _ = newPasskey([]byte(`{"type":"webauthn.create","challenge":"x","origin":"https://helm.example"}`), b, rp, false)
		}
	}
	if _, _, err := cborItem([]byte(strings.Repeat("\x81", 10000)), 0); err == nil {
		t.Error("accepted endless nesting")
	}
}
