package server

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestCopySealing(t *testing.T) {
	salt := bytes.Repeat([]byte{7}, 16)
	key, _ := copyKey("correct horse ö", salt, 1000)
	b, err := sealCopy([]byte("PK secret content"), key, salt, 1000)
	if err != nil || bytes.Contains(b, []byte("secret")) || !isCopy(b) {
		t.Fatalf("%v %q", err, b)
	}
	if got, err := openCopy(b, "correct horse ö"); err != nil || string(got) != "PK secret content" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := openCopy(b, "correct horse o"); err != errCopyPass {
		t.Errorf("wrong passphrase: %v", err)
	}
	for _, i := range []int{13, 30, copyHeader + 1, len(b) - 1} {
		c := bytes.Clone(b)
		c[i] ^= 1
		if _, err := openCopy(c, "correct horse ö"); err == nil {
			t.Errorf("a changed byte %d was accepted", i)
		}
	}
	c := bytes.Clone(b)
	copy(c[8:12], []byte{0xff, 0xff, 0xff, 0xff})
	start := time.Now()
	if _, err := openCopy(c, "x"); err == nil || time.Since(start) > time.Second {
		t.Error("a file must not be able to keep the server busy")
	}
	for n := range copyHeader + 16 {
		if _, err := openCopy(b[:n], "x"); err == nil {
			t.Error("accepted a cut file")
		}
	}
}

func TestParseShare(t *testing.T) {
	for in, want := range map[string]string{
		`\\nas\backups`: "nas|backups|", `\\nas\Back ups$\helm\pi\`: "nas|Back ups$|helm/pi", "smb://nas.local/b/x": "nas.local|b|x", "//192.168.1.5/b": "192.168.1.5|b|",
		"nas/backups": "", `\\nas`: "", `C:\x\y`: "", `\\nas\b\..\c`: "", "smb://user:pw@nas/b": "", `\\nas\b\a"b`: "", `\\-o\b`: "", "": "", `\\nas\b,uid=0`: "nas|b,uid=0|",
	} {
		s, err := parseShare(in)
		got := ""
		if err == nil {
			got = strings.Join([]string{s.Host, s.Share, s.Sub}, "|")
		}
		if got != want {
			t.Errorf("%q: got %q (%v), want %q", in, got, err, want)
		}
	}
}

func TestCopyOverdueAlert(t *testing.T) {
	s := newTestServer(t)
	now := time.Now().UTC()
	devs := []Device{{ID: "a", Name: "Anna"}}
	set := Settings{BackupCopy: BackupCopy{Enabled: true, Devices: []string{"a"}, Since: now.Add(-time.Hour)}}
	if c := s.copyConditions(set, devs, now); len(c) != 0 {
		t.Errorf("just switched on: %+v", c)
	}
	set.BackupCopy.Since = now.Add(-100 * time.Hour)
	if c := s.copyConditions(set, devs, now); len(c) != 1 || !strings.Contains(c[0].title, "Anna") {
		t.Errorf("never made: %+v", c)
	}
	set.BackupCopy.State = map[string]*CopyState{"a": {At: now.Add(-24 * time.Hour), Err: "disk full"}}
	if c := s.copyConditions(set, devs, now); len(c) != 0 {
		t.Errorf("made yesterday: %+v", c)
	}
	if c := s.copyConditions(set, nil, now); len(c) != 1 || !strings.Contains(c[0].title, "removed PC") {
		t.Errorf("PC removed: %+v", c)
	}
	set.BackupCopy.Share = &CopyShare{Address: `\\nas\b`}
	if c := s.copyConditions(set, devs, now); len(c) != 1 || !strings.Contains(c[0].title, "network share") {
		t.Errorf("share: %+v", c)
	}
}
