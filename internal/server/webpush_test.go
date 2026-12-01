package server

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The worked example in RFC 8291 appendix A.
func TestEncryptPushRFC8291Example(t *testing.T) {
	dec := func(s string) []byte {
		b, err := pushB64.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	asPriv, err := ecdh.P256().NewPrivateKey(dec("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	uaPub := dec("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	got, err := encryptPush([]byte("When I grow up, I want to be a watermelon"), uaPub, dec("BTBZMqHH6r4Tts7J_aSIgg"), asPriv, dec("DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if pushB64.EncodeToString(got) != want {
		t.Fatalf("ciphertext differs from the RFC example:\n got %s\nwant %s", pushB64.EncodeToString(got), want)
	}
}

func TestVapidAuthVerifies(t *testing.T) {
	s := newTestServer(t)
	k, pub, err := s.vapidKeys()
	if err != nil {
		t.Fatal(err)
	}
	k2, pub2, _ := s.vapidKeys()
	if pub != pub2 || k.D.Cmp(k2.D) != 0 {
		t.Fatal("the key must be created once and kept")
	}
	h, err := vapidAuth(k, pub, "https://fcm.googleapis.com/fcm/send/abc", "mailto:a@b.test", time.Now())
	if err != nil || !strings.HasPrefix(h, "vapid t=") || !strings.HasSuffix(h, ", k="+pub) {
		t.Fatalf("bad header: %v %s", err, h)
	}
	jwt := strings.TrimSuffix(strings.TrimPrefix(h, "vapid t="), ", k="+pub)
	parts := strings.Split(jwt, ".")
	sig, _ := pushB64.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(&k.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the signature does not verify")
	}
}

func TestPushHostAllowlist(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/x":       true,
		"https://updates.push.services.mozilla.com/x": true,
		"https://web.push.apple.com/x":                true,
		"http://fcm.googleapis.com/x":                 false,
		"https://127.0.0.1/x":                         false,
		"https://evil.example.com/x":                  false,
		"https://fcm.googleapis.com.evil.test/x":      false,
	} {
		if pushHostOK(u) != ok {
			t.Errorf("pushHostOK(%q) = %v, want %v", u, !ok, ok)
		}
	}
}

func TestPushSubscribeFlow(t *testing.T) {
	s := newTestServer(t)
	sess := &session{User: "admin", Role: "admin"}
	call := func(h func(http.ResponseWriter, *http.Request, *session), body string) int {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		h(w, r, sess)
		return w.Code
	}
	key := pushB64.EncodeToString(append([]byte{4}, make([]byte, 64)...))
	auth := pushB64.EncodeToString(make([]byte, 16))
	if c := call(s.handlePushSubscribe, `{"endpoint":"https://evil.example.com/x","p256dh":"`+key+`","auth":"`+auth+`"}`); c != 400 {
		t.Fatalf("a foreign endpoint was accepted: %d", c)
	}
	if c := call(s.handlePushSubscribe, `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","p256dh":"`+key+`","auth":"`+auth+`","label":"Phone"}`); c != 200 {
		t.Fatalf("subscribe failed: %d", c)
	}
	var n int
	s.db.view(func(d *dbData) { n = len(d.Push.Subs) })
	if n != 1 {
		t.Fatalf("subs = %d", n)
	}
	if c := call(s.handlePushUnsubscribe, `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc"}`); c != 200 {
		t.Fatal("unsubscribe failed")
	}
	s.db.view(func(d *dbData) { n = len(d.Push.Subs) })
	if n != 0 {
		t.Fatalf("subs after unsubscribe = %d", n)
	}
}
