package e2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (e *env) upload(t *testing.T, b []byte, pass string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/backups/upload", bytes.NewReader(b))
	req.Header.Set("X-CSRF-Token", e.csrf)
	if pass != "" {
		req.Header.Set("X-Helm-Passphrase", base64.StdEncoding.EncodeToString([]byte(pass)))
	}
	r, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	out, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(out)
}

// A backup copy goes to a PC encrypted, is checked there, old copies are tidied, and the file alone with the passphrase
// brings everything back on another server.
func TestBackupCopyOnAPC(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	dir := filepath.Join(t.TempDir(), "copies") // does not exist yet
	put := map[string]any{"enabled": true, "devices": []string{id}, "folder": dir, "passphrase": "blue boat harbour 7ö"}
	if st, b := e.do("PUT", "/api/settings/backup-copy", map[string]any{"enabled": true, "devices": []string{id}, "passphrase": "short"}); st != 400 {
		t.Errorf("short passphrase: %d %s", st, b)
	}
	st, b := e.do("PUT", "/api/settings/backup-copy", put)
	if st != 200 || strings.Contains(string(b), "harbour") || !strings.Contains(string(b), `"passSet":true`) {
		t.Fatalf("save: %d %s", st, b)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 16 { // older copies, and a file of the owner's
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("helm-backup-202001%02d-000000.helmbackup", i+1)), []byte("x"), 0o600)
	}
	os.WriteFile(filepath.Join(dir, "holiday.jpg"), []byte("x"), 0o600)
	st, b = e.do("POST", "/api/settings/backup-copy/now", map[string]any{})
	if st != 200 || !strings.Contains(string(b), `"path":"`+dir) {
		t.Fatalf("copy: %d %s", st, b)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.helmbackup"))
	if len(files) != 14 {
		t.Errorf("%d copies kept, want 14", len(files))
	}
	if _, err := os.Stat(filepath.Join(dir, "holiday.jpg")); err != nil {
		t.Error("a file that is not a copy was deleted")
	}
	newest := files[len(files)-1]
	sealed, _ := os.ReadFile(newest)
	if len(sealed) < 500 || bytes.Contains(sealed, []byte("state.json")) || bytes.Contains(sealed, []byte("PK\x03\x04")) {
		t.Fatalf("the copy is not encrypted (%d bytes)", len(sealed))
	}

	// another server, after the first one died
	n := newEnv(t)
	n.login()
	if st, m := n.upload(t, sealed, ""); st != 422 || !strings.Contains(m, "passphrase_required") {
		t.Errorf("without passphrase: %d %s", st, m)
	}
	if st, m := n.upload(t, sealed, "wrong"); st != 400 || !strings.Contains(m, "passphrase") {
		t.Errorf("wrong passphrase: %d %s", st, m)
	}
	st, m := n.upload(t, sealed, "blue boat harbour 7ö")
	if st != 200 {
		t.Fatalf("upload: %d %s", st, m)
	}
	name := strings.Split(m, `"`)[3]
	if st, b := n.do("POST", "/api/backups/restore", map[string]string{"name": name}); st != 200 {
		t.Fatalf("restore: %d %s", st, b)
	}
	if b, _ := os.ReadFile(filepath.Join(n.dataDir, "state.json")); !strings.Contains(string(b), id) {
		t.Error("the PC is missing after the restore")
	}
}

// Why a PC was away is asked and answered over the real connection: a goodbye when the agent stops, and maintenance.
func TestAwayAndMaintenance(t *testing.T) {
	e := newEnv(t)
	e.login()
	st, b := e.do("POST", "/api/tokens", map[string]any{"label": "x", "hours": 1, "maxUses": 1})
	if st != 200 {
		t.Fatal(st)
	}
	stop, _ := e.startAgent(t, strings.Split(strings.SplitAfter(string(b), `"token":"`)[1], `"`)[0])
	d := e.waitDevice(func(d devView) bool { return d.Online })
	e.do("POST", "/api/devices/"+d.ID+"/approve", nil)
	if st, b := e.do("POST", "/api/devices/"+d.ID+"/maintenance", map[string]any{"on": true, "hours": 4, "note": "new disk"}); st != 200 || !strings.Contains(string(b), `"note":"new disk"`) {
		t.Fatalf("maintenance: %d %s", st, b)
	}
	stop()
	e.waitDevice(func(d devView) bool { return !d.Online })
	_, b = e.do("GET", "/api/devices/"+d.ID, nil)
	if !strings.Contains(string(b), "orderly way") || !strings.Contains(string(b), `"maintenance":{`) {
		t.Errorf("%s", b)
	}
	if st, b := e.do("POST", "/api/devices/"+d.ID+"/maintenance", map[string]any{"on": false}); st != 200 || strings.Contains(string(b), `"maintenance"`) {
		t.Errorf("off: %d %s", st, b)
	}
}
