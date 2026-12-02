package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Phone notifications: standard Web Push (RFC 8030, encrypted per RFC 8291, signed per RFC 8292), so the installed
// console (PWA) on a phone gets alerts with the screen off. Built on the standard library only.

// PushSub is one browser or phone that asked for notifications.
type PushSub struct {
	User     string    `json:"user"`
	Endpoint string    `json:"endpoint"`
	P256dh   string    `json:"p256dh"` // the browser's public key, base64url
	Auth     string    `json:"auth"`   // the browser's auth secret, base64url
	Label    string    `json:"label,omitempty"`
	Created  time.Time `json:"created"`
}

// PushState holds the server's signing key and every subscription.
type PushState struct {
	Priv string     `json:"priv,omitempty"` // VAPID private key (32 bytes), base64url
	Pub  string     `json:"pub,omitempty"`  // VAPID public key (65 bytes uncompressed), base64url
	Subs []*PushSub `json:"subs,omitempty"`
}

var pushB64 = base64.RawURLEncoding

// pushHostOK limits where a subscription may point: the push services browsers use. This keeps the server from being
// made to call arbitrary addresses.
func pushHostOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, suf := range []string{".googleapis.com", ".mozilla.com", ".mozaws.net", ".windows.com", ".apple.com", ".push.apple.com"} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	return false
}

// vapidKeys returns the signing key, creating it the first time.
func (s *Server) vapidKeys() (*ecdsa.PrivateKey, string, error) {
	var priv, pub string
	s.db.view(func(d *dbData) { priv, pub = d.Push.Priv, d.Push.Pub })
	if priv == "" {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, "", err
		}
		ek, err := k.ECDH()
		if err != nil {
			return nil, "", err
		}
		priv, pub = pushB64.EncodeToString(k.D.FillBytes(make([]byte, 32))), pushB64.EncodeToString(ek.PublicKey().Bytes())
		s.db.update(func(d *dbData) {
			if d.Push.Priv == "" {
				d.Push.Priv, d.Push.Pub = priv, pub
			} else {
				priv, pub = d.Push.Priv, d.Push.Pub
			}
		})
	}
	raw, err := pushB64.DecodeString(priv)
	if err != nil || len(raw) != 32 {
		return nil, "", errors.New("the notification key is damaged")
	}
	k := new(ecdsa.PrivateKey)
	k.Curve = elliptic.P256()
	k.D = new(big.Int).SetBytes(raw)
	k.PublicKey.X, k.PublicKey.Y = k.Curve.ScalarBaseMult(raw)
	return k, pub, nil
}

// vapidAuth builds the Authorization header for one push service.
func vapidAuth(k *ecdsa.PrivateKey, pub, endpoint, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	hdr, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": subject})
	signing := pushB64.EncodeToString(hdr) + "." + pushB64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	r, sg, err := ecdsa.Sign(rand.Reader, k, sum[:])
	if err != nil {
		return "", err
	}
	sig := append(r.FillBytes(make([]byte, 32)), sg.FillBytes(make([]byte, 32))...)
	return "vapid t=" + signing + "." + pushB64.EncodeToString(sig) + ", k=" + pub, nil
}

// encryptPush encrypts a message for one subscription (RFC 8291, aes128gcm). asPriv and salt are random in use and
// fixed only by the test that checks the RFC's own example.
func encryptPush(plain []byte, uaPub, authSecret []byte, asPriv *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	curve := ecdh.P256()
	ua, err := curve.NewPublicKey(uaPub)
	if err != nil {
		return nil, errors.New("invalid subscription key")
	}
	if len(authSecret) != 16 {
		return nil, errors.New("invalid subscription auth secret")
	}
	if asPriv == nil {
		if asPriv, err = curve.GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	if salt == nil {
		salt = make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
	}
	asPub := asPriv.PublicKey().Bytes()
	shared, err := asPriv.ECDH(ua)
	if err != nil {
		return nil, err
	}
	prkKey, err := hkdf.Extract(sha256.New, shared, authSecret)
	if err != nil {
		return nil, err
	}
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Expand(sha256.New, prkKey, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	padded := append(append([]byte{}, plain...), 0x02) // one record, so this is the last one
	var out bytes.Buffer
	out.Write(salt)
	_ = binary.Write(&out, binary.BigEndian, uint32(4096))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(gcm.Seal(nil, nonce, padded, nil))
	return out.Bytes(), nil
}

var pushClient = &http.Client{Timeout: 15 * time.Second}

// sendPush delivers one message. gone is true when the push service says the subscription no longer exists.
func (s *Server) sendPush(ctx context.Context, sub *PushSub, payload []byte, subject string) (gone bool, err error) {
	if !pushHostOK(sub.Endpoint) {
		return true, errors.New("not a push service address")
	}
	k, pub, err := s.vapidKeys()
	if err != nil {
		return false, err
	}
	uaPub, err1 := pushB64.DecodeString(sub.P256dh)
	auth, err2 := pushB64.DecodeString(sub.Auth)
	if err1 != nil || err2 != nil {
		return true, errors.New("invalid subscription")
	}
	body, err := encryptPush(payload, uaPub, auth, nil, nil)
	if err != nil {
		return true, err
	}
	authz, err := vapidAuth(k, pub, sub.Endpoint, subject, time.Now())
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", authz)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	resp, err := pushClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		return true, fmt.Errorf("subscription expired (HTTP %d)", resp.StatusCode)
	case resp.StatusCode >= 300:
		return false, fmt.Errorf("push service answered HTTP %d", resp.StatusCode)
	}
	return false, nil
}

var pushSubject sync.Map // "subject" -> string, set from the first console request so the push service has a contact

func (s *Server) pushSubjectNow() string {
	if v, ok := pushSubject.Load("subject"); ok {
		return v.(string)
	}
	return "mailto:admin@example.com"
}

// pushPayload turns an alert message into a notification.
func pushPayload(text string) []byte {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "Helm Cloud:"), "Helm:"))
	title, body, _ := strings.Cut(text, "\n")
	b, _ := json.Marshal(map[string]string{"title": firstLine(title, 120), "body": firstLine(strings.TrimSpace(body), 300), "url": "/#/alerts", "tag": "helm-" + firstLine(title, 40)})
	return b
}

// pushAll sends a message to every subscribed phone and browser, dropping subscriptions that have expired.
func (s *Server) pushAll(text string) {
	var subs []*PushSub
	s.db.view(func(d *dbData) { subs = append(subs, d.Push.Subs...) })
	if len(subs) == 0 {
		return
	}
	payload, subject := pushPayload(text), s.pushSubjectNow()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var dead []string
		for _, sub := range subs {
			if gone, err := s.sendPush(ctx, sub, payload, subject); err != nil {
				s.log.Printf("push: %v", err)
				if gone {
					dead = append(dead, sub.Endpoint)
				}
			}
		}
		if len(dead) > 0 {
			s.db.update(func(d *dbData) {
				keep := d.Push.Subs[:0]
				for _, x := range d.Push.Subs {
					drop := false
					for _, e := range dead {
						if x.Endpoint == e {
							drop = true
						}
					}
					if !drop {
						keep = append(keep, x)
					}
				}
				d.Push.Subs = keep
			})
		}
	}()
}

func (s *Server) handlePushKey(w http.ResponseWriter, r *http.Request, sess *session) {
	_, pub, err := s.vapidKeys()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	pushSubject.Store("subject", s.baseURL(r))
	writeJSON(w, 200, map[string]any{"key": pub})
}

// handlePushStatus says whether this browser's subscription is known, and how many devices the user has.
func (s *Server) handlePushStatus(w http.ResponseWriter, r *http.Request, sess *session) {
	ep := r.URL.Query().Get("endpoint")
	n, here := 0, false
	s.db.view(func(d *dbData) {
		for _, x := range d.Push.Subs {
			if x.User == sess.User {
				n++
				if ep != "" && x.Endpoint == ep {
					here = true
				}
			}
		}
	})
	writeJSON(w, 200, map[string]any{"devices": n, "here": here})
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		Endpoint string `json:"endpoint"`
		P256dh   string `json:"p256dh"`
		Auth     string `json:"auth"`
		Label    string `json:"label"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !pushHostOK(req.Endpoint) || len(req.Endpoint) > 1000 {
		writeErr(w, 400, "this browser's push service is not supported")
		return
	}
	if k, err := pushB64.DecodeString(req.P256dh); err != nil || len(k) != 65 {
		writeErr(w, 400, "invalid subscription key")
		return
	}
	if a, err := pushB64.DecodeString(req.Auth); err != nil || len(a) != 16 {
		writeErr(w, 400, "invalid subscription secret")
		return
	}
	full := false
	s.db.update(func(d *dbData) {
		mine := 0
		for _, x := range d.Push.Subs {
			if x.User == sess.User && x.Endpoint != req.Endpoint {
				mine++
			}
		}
		if mine >= 10 || len(d.Push.Subs) >= 100 {
			full = true
			return
		}
		keep := d.Push.Subs[:0]
		for _, x := range d.Push.Subs {
			if x.Endpoint != req.Endpoint {
				keep = append(keep, x)
			}
		}
		d.Push.Subs = append(keep, &PushSub{User: sess.User, Endpoint: req.Endpoint, P256dh: req.P256dh, Auth: req.Auth, Label: firstLine(req.Label, 60), Created: time.Now().UTC()})
	})
	if full {
		writeErr(w, 400, "too many devices are subscribed; remove one first")
		return
	}
	s.record(r, "push_subscribed", "", firstLine(req.Label, 60))
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.db.update(func(d *dbData) {
		keep := d.Push.Subs[:0]
		for _, x := range d.Push.Subs {
			if !(x.Endpoint == req.Endpoint && x.User == sess.User) {
				keep = append(keep, x)
			}
		}
		d.Push.Subs = keep
	})
	writeJSON(w, 200, map[string]any{"ok": true})
}

// handlePushTest sends a test notification to the caller's own devices and reports what each push service said.
func (s *Server) handlePushTest(w http.ResponseWriter, r *http.Request, sess *session) {
	var subs []*PushSub
	s.db.view(func(d *dbData) {
		for _, x := range d.Push.Subs {
			if x.User == sess.User {
				subs = append(subs, x)
			}
		}
	})
	if len(subs) == 0 {
		writeErr(w, 400, "turn notifications on for a phone or browser first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	payload, sent := pushPayload("Helm Cloud: Test notification\nThis is how Helm Cloud alerts will look on this device."), 0
	var lastErr string
	for _, sub := range subs {
		if _, err := s.sendPush(ctx, sub, payload, s.baseURL(r)); err != nil {
			lastErr = err.Error()
		} else {
			sent++
		}
	}
	if sent == 0 {
		writeErr(w, 502, lastErr)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "sent": sent, "failed": len(subs) - sent})
}
