package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"helm/internal/proto"
)

func TestCheckAndFetch(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	good := []byte("the installer")
	sign := func(version, name string, b []byte) proto.UpdateInfo {
		sum := sha256.Sum256(b)
		h := hex.EncodeToString(sum[:])
		return proto.UpdateInfo{Version: version, SHA256: h, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, proto.SignedMessage(version, "dist", name, h)))}
	}
	info, body, code := sign("2.1.16", Installer, good), good, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl/"+Installer {
			_, _ = w.Write(body)
			return
		}
		w.WriteHeader(code)
		if code == 200 {
			_ = json.NewEncoder(w).Encode(info)
		}
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "x.msi")

	in, err := Check(t.Context(), srv.URL+"/some/page", Installer, "2.1.15")
	if err != nil || in == nil {
		t.Fatal(in, err)
	}
	if err := Fetch(t.Context(), srv.URL, Installer, in, pub, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != string(good) {
		t.Fatalf("%q", b)
	}
	// the same version, and one that is older, are no update
	for _, cur := range []string{"2.1.16", "2.2.0"} {
		if in, err := Check(t.Context(), srv.URL, Installer, cur); in != nil || err != nil {
			t.Errorf("%s: %v %v", cur, in, err)
		}
	}
	// nothing that was not signed as this file in this version is kept
	bad := map[string]func(){
		"changed file":      func() { body = []byte("something else") },
		"signed as another": func() { info = sign("2.1.16", Portable, good) },
		"an old one renamed": func() {
			info = sign("2.1.3", Installer, good)
			info.Version = "2.1.16"
		},
	}
	for name, f := range bad {
		body, info = good, sign("2.1.16", Installer, good)
		f()
		in, err := Check(t.Context(), srv.URL, Installer, "2.1.15")
		if err != nil || in == nil {
			t.Fatal(name, in, err)
		}
		if Fetch(t.Context(), srv.URL, Installer, in, pub, dst) == nil {
			t.Errorf("%s was accepted", name)
		}
		if _, err := os.Stat(dst); err == nil {
			t.Errorf("%s was left on the disk", name)
		}
	}
	for _, code = range []int{204, 404} {
		if in, err := Check(t.Context(), srv.URL, Installer, "2.1.15"); in != nil || err != nil {
			t.Errorf("HTTP %d: %v %v", code, in, err)
		}
	}
	code = 500
	if _, err := Check(t.Context(), srv.URL, Installer, "2.1.15"); err == nil {
		t.Error("an error of the server went unnoticed")
	}
}

func TestOrigin(t *testing.T) {
	for in, want := range map[string]string{"https://a.ts.net/x?y": "https://a.ts.net", " http://10.0.0.2:8080 ": "http://10.0.0.2:8080", "file:///c:/x": "", "": "", "https://": ""} {
		if got := Origin(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
