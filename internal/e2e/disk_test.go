package e2e

import (
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"helm/internal/server"
)

type diskInfo struct {
	Known, KeyReady, Allowed bool
	Disk                     struct{ State string }
	Keys                     []struct{ Ref, ID, Gone, ViewedBy string }
}

func (e *env) disk(id string, cond func(d diskInfo) bool) diskInfo {
	e.t.Helper()
	var d diskInfo
	for i := 0; i < 100; i++ {
		d = diskInfo{}
		e.json("GET", "/api/devices/"+id+"/disk", nil, &d)
		if cond(d) {
			return d
		}
		time.Sleep(100 * time.Millisecond)
	}
	e.t.Fatalf("disk state never came: %+v", d)
	return d
}

// From the button to the stored key, and back to the person who needs it.
func TestEncryptAndReadTheKey(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	e.disk(id, func(d diskInfo) bool { return d.Known && d.Disk.State == "off" })
	if j := e.cmd(id, "disk.encrypt", map[string]any{}); j.Status != "ok" {
		t.Fatalf("encrypt: %+v", j)
	}
	d := e.disk(id, func(d diskInfo) bool { return d.Disk.State == "restart" && d.KeyReady })
	if j := e.cmd(id, "disk.encrypt", map[string]any{}); j.Status != "error" {
		t.Error("a second time must be refused")
	}
	var k struct{ Key string }
	if st := e.json("POST", "/api/devices/"+id+"/disk/key", map[string]string{"ref": d.Keys[0].Ref}, &k); st != 200 || len(k.Key) != 55 {
		t.Fatalf("key: %d %+v", st, k)
	}
	if d = e.disk(id, func(d diskInfo) bool { return true }); d.Keys[0].ViewedBy != "admin" {
		t.Error("the viewing is not noted")
	}
	// the key is in no other answer and in no file
	_, jobs := e.do("GET", "/api/devices/"+id+"/jobs", nil)
	_, audit := e.do("GET", "/api/audit?limit=100", nil)
	_, disks := e.do("GET", "/api/disks", nil)
	if !strings.Contains(string(audit), "disk_key_viewed") {
		t.Error("the viewing is not in the activity log")
	}
	time.Sleep(2500 * time.Millisecond) // the database is saved with a delay
	all := string(jobs) + string(audit) + string(disks)
	_ = filepath.Walk(e.dataDir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			all += string(b)
		}
		return nil
	})
	if strings.Contains(all, k.Key) {
		t.Error("the key leaked")
	}

	// a read-only user sees the state but no key
	var added, me struct{ Secret, Csrf string }
	if st := e.json("POST", "/api/users", map[string]string{"user": "looker", "password": "Another-Horse-9-Battery", "role": "viewer"}, &added); st != 200 {
		t.Fatalf("user: %d", st)
	}
	jar, _ := cookiejar.New(nil)
	v := &env{dataDir: e.dataDir, t: t, srv: e.srv, ts: e.ts, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	if st := v.json("POST", "/api/login", map[string]string{"user": "looker", "password": "Another-Horse-9-Battery", "code": server.TOTPNow(added.Secret, time.Now())}, &me); st != 200 {
		t.Fatalf("login: %d", st)
	}
	v.csrf = me.Csrf
	if st, _ := v.do("GET", "/api/devices/"+id+"/disk", nil); st != 200 {
		t.Errorf("state for a read-only user: %d", st)
	}
	if st, _ := v.do("POST", "/api/devices/"+id+"/disk/key", map[string]string{"ref": d.Keys[0].Ref}); st != 403 {
		t.Errorf("a read-only user must not see a key: %d", st)
	}
	// removing the PC keeps its key
	if st, b := e.do("DELETE", "/api/devices/"+id, nil); st != 200 {
		t.Fatalf("delete: %d %s", st, b)
	}
	var list []struct {
		ID      string
		Removed bool
		Keys    []struct{ Ref string }
	}
	e.json("GET", "/api/disks", nil, &list)
	if len(list) != 1 || !list[0].Removed || len(list[0].Keys) != 1 {
		t.Fatalf("removed PC: %+v", list)
	}
	if st := e.json("POST", "/api/devices/"+id+"/disk/key", map[string]string{"ref": list[0].Keys[0].Ref}, &k); st != 200 {
		t.Errorf("key of a removed PC: %d", st)
	}
	if st, _ := e.do("DELETE", "/api/disks/"+id, nil); st != 200 {
		t.Errorf("forget: %d", st)
	}
	if st, _ := e.do("POST", "/api/devices/"+id+"/disk/key", map[string]string{"ref": list[0].Keys[0].Ref}); st != 404 {
		t.Errorf("after forgetting: %d", st)
	}
}

func TestKeysOfEncryptedPCsAreCollectedAndReplaced(t *testing.T) {
	t.Setenv("HELM_FAKE_DISK", "on")
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	d := e.disk(id, func(d diskInfo) bool { return d.Disk.State == "on" && d.KeyReady })
	if j := e.cmd(id, "disk.rotate", map[string]any{"ids": []string{d.Keys[0].ID}}); j.Status != "ok" {
		t.Fatalf("rotate: %+v", j)
	}
	n := e.disk(id, func(d diskInfo) bool { return len(d.Keys) == 2 })
	if n.Keys[0].ID == d.Keys[0].ID || n.Keys[1].ID != d.Keys[0].ID || n.Keys[0].Gone != "" || n.Keys[1].Gone == "" {
		t.Errorf("the new key comes first and the old one is kept as out of date: %+v", n.Keys)
	}
}
