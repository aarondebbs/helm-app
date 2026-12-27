package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"helm/internal/proto"
)

func TestShareArgsAreChecked(t *testing.T) {
	good := proto.ShareArgs{Host: "nas.local", Share: "Back ups$", Sub: "helm/pi", User: `HOME\anna`, Pass: `p,"ä b`}
	if err := checkShare(good); err != nil {
		t.Error(err)
	}
	for _, edit := range []func(*proto.ShareArgs){
		func(s *proto.ShareArgs) { s.Host = "-o" }, func(s *proto.ShareArgs) { s.Host = "a b" }, func(s *proto.ShareArgs) { s.Host = "" },
		func(s *proto.ShareArgs) { s.Share = "a/b" }, func(s *proto.ShareArgs) { s.Share = ".." }, func(s *proto.ShareArgs) { s.Share = "" },
		func(s *proto.ShareArgs) { s.Sub = "../x" }, func(s *proto.ShareArgs) { s.Sub = `a\b` }, func(s *proto.ShareArgs) { s.Sub = "a//b" },
		func(s *proto.ShareArgs) { s.Pass = "a\nusername=root" }, func(s *proto.ShareArgs) { s.User = "a\x00" },
	} {
		s := good
		edit(&s)
		if checkShare(s) == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

// Opens a real share on this machine. The workflow makes one, with a user of its own, and names it in the environment.
func TestShareForReal(t *testing.T) {
	addr := os.Getenv("HELM_TEST_SHARE") // host/share
	if addr == "" {
		t.Skip("no share to test with")
	}
	host, share, _ := strings.Cut(addr, "/")
	s := proto.ShareArgs{Host: host, Share: share, User: os.Getenv("HELM_TEST_SHARE_USER"), Pass: os.Getenv("HELM_TEST_SHARE_PASS")}
	bad := s
	bad.Pass = "not-the-password"
	if dir, err := openShare(context.Background(), bad); err == nil {
		closeShare(bad)
		t.Errorf("a wrong password opened %s", dir)
	} else {
		t.Logf("wrong password: %v", err)
		if strings.Contains(err.Error(), bad.Pass) {
			t.Error("the password is in the error")
		}
	}
	for range 2 { // twice: closing must leave nothing behind
		dir, err := openShare(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("open at %s", dir)
		f := filepath.Join(dir, "helm-test.txt")
		if err := os.WriteFile(f, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(f); err != nil || string(b) != "hello" {
			t.Fatalf("%q %v", b, err)
		}
		if err := os.Remove(f); err != nil {
			t.Error(err)
		}
		if err := closeShare(s); err != nil {
			t.Errorf("close: %v", err)
		}
	}
}
