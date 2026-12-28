package server

import (
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

const (
	keyA = "110000-110407-110814-111221-111628-112035-112442-112849"
	keyB = "121000-121407-121814-122221-122628-123035-123442-123849"
	idA  = "A1B2C301-1111-4222-8333-0123456789AB"
	idB  = "A1B2C302-1111-4222-8333-0123456789AB"
)

func diskServer(t *testing.T, dir string) *Server {
	t.Helper()
	s, err := New(Config{DataDir: dir, Dev: true, Version: "2.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func openKeys(t *testing.T, v *vault, dev string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	_, ks := v.list(dev)
	for _, k := range ks {
		if k.Sealed != "" {
			t.Error("list must not hand out sealed keys")
		}
		_, p, err := v.open(dev, k.Ref, "tester")
		if err != nil {
			t.Fatal(err)
		}
		out[p] = k.Gone.IsZero()
	}
	return out
}

func TestVaultKeepsKeysAndHidesThem(t *testing.T) {
	dir := t.TempDir()
	v, _, err := openVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := v.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idA, Key: keyA}}, true, false, false); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, vaultFile))
	if len(b) == 0 || strings.Contains(string(b), "110407") {
		t.Fatalf("the file must exist when store returns and must not show the key: %s", b)
	}
	if n, _ := v.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idA, Key: keyA}}, true, false, false); n != 0 {
		t.Error("the same key is not stored twice")
	}
	// a replaced key is kept as out of date
	v.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idB, Key: keyB}}, true, false, false)
	v2, n, err := openVault(dir)
	if err != nil || n != nil {
		t.Fatal(n, err)
	}
	if got := openKeys(t, v2, "pc"); len(got) != 2 || got[keyA] || !got[keyB] {
		t.Errorf("after a restart: %v", got)
	}
	// a report that does not claim to be complete changes nothing
	v2.store("pc", "Desk", "bitlocker", nil, false, false, false)
	if !openKeys(t, v2, "pc")[keyB] {
		t.Error("the key in use was marked as out of date")
	}
	if _, ks := v2.list("pc"); ks[0].Viewed.IsZero() || ks[0].ViewedBy != "tester" {
		t.Error("a viewing is noted")
	}
	// moved to another PC in the file, a sealed key does not open
	if _, err := unseal(v2.secret, "other", v2.d.PCs["pc"].Keys[0].Sealed); err == nil {
		t.Error("a sealed key belongs to one PC")
	}
}

func TestVaultSaysSoWhenItCannotSave(t *testing.T) {
	dir := t.TempDir()
	v, _, _ := openVault(dir)
	v.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idA, Key: keyA}}, true, false, false)
	if err := os.Mkdir(filepath.Join(dir, vaultFile+".tmp"), 0o700); err != nil { // the write must fail, also for root
		t.Fatal(err)
	}
	if _, err := v.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idB, Key: keyB}}, true, false, false); err == nil {
		t.Fatal("a key that is not on disk must not be reported as stored")
	}
	if _, ks := v.list("pc"); len(ks) != 1 || !ks[0].Gone.IsZero() {
		t.Errorf("a failed save must change nothing: %+v", ks)
	}
}

func TestVaultNeverDropsAKeyInUse(t *testing.T) {
	v, _, _ := openVault(t.TempDir())
	v.store("pc", "Desk", "filevault", []proto.DiskKey{{ID: "filevault", Key: "KEEP-0000-0000-0000-0000-0000"}}, false, false, false)
	for i := 0; i < maxOldKeys+20; i++ {
		id := "B1B2C3" + hex.EncodeToString([]byte{byte(i)}) + "-1111-4222-8333-0123456789AB"
		v.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: strings.ToUpper(id), Key: keyA}, {ID: idA, Key: keyB}}, false, false, false)
	}
	_ = v.change(func(d *vaultData, _ []byte) (bool, error) {
		for i, k := range d.PCs["pc"].Keys {
			if i > 0 && k.ID != idA {
				k.Gone = time.Now()
			}
		}
		d.PCs["pc"].trim()
		return true, nil
	})
	_, ks := v.list("pc")
	inUse := 0
	for _, k := range ks {
		if k.Gone.IsZero() {
			inUse++
		}
	}
	if len(ks) != maxOldKeys+2 || inUse != 2 {
		t.Errorf("%d keys, %d in use", len(ks), inUse)
	}
}

func TestKeysSurviveBackupRestoreAndDamage(t *testing.T) {
	dir := t.TempDir()
	s := diskServer(t, dir)
	s.st.SetAdmin("admin", "a-long-test-password-1", "")
	s.vault.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idA, Key: keyA}}, true, false, false)
	bi, err := s.makeBackup("backup")
	if err != nil {
		t.Fatal(err)
	}
	zip, _ := os.ReadFile(filepath.Join(s.backupDir(), bi.Name))

	// a restore on a new server brings the key along
	other := diskServer(t, t.TempDir())
	other.st.SetAdmin("admin", "a-long-test-password-1", "")
	other.vault.store("pc2", "New", "bitlocker", []proto.DiskKey{{ID: idB, Key: keyB}}, true, false, false)
	if err := other.restoreBackup(zip); err != nil {
		t.Fatal(err)
	}
	if !openKeys(t, other.vault, "pc")[keyA] || !openKeys(t, other.vault, "pc2")[keyB] {
		t.Error("a restore must add the keys of the backup and keep those that are here")
	}
	// restoring an old backup does not lose a newer key
	s.vault.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idB, Key: keyB}}, true, false, false)
	if err := s.restoreBackup(zip); err != nil {
		t.Fatal(err)
	}
	if got := openKeys(t, s.vault, "pc"); !got[keyB] || len(got) != 2 {
		t.Errorf("after restoring an old backup: %v", got)
	}
	// a damaged file is moved aside and repaired from the newest backup
	for _, broken := range []string{vaultFile, vaultSecret} {
		d2 := t.TempDir()
		os.Mkdir(filepath.Join(d2, "backups"), 0o700)
		os.WriteFile(filepath.Join(d2, "backups", bi.Name), zip, 0o600)
		js, sec := vaultFromBackup(zip)
		os.WriteFile(filepath.Join(d2, vaultFile), js, 0o600)
		os.WriteFile(filepath.Join(d2, vaultSecret), sec, 0o600)
		os.WriteFile(filepath.Join(d2, broken), []byte("\x00\x00"), 0o600)
		v, n, err := openVault(d2)
		if err != nil || n == nil {
			t.Fatal(broken, n, err)
		}
		if !openKeys(t, v, "pc")[keyA] {
			t.Error(broken, "was not repaired")
		}
		if m, _ := filepath.Glob(filepath.Join(d2, broken+".damaged-*")); len(m) != 1 {
			t.Error("the damaged file must be kept")
		}
	}
}

func TestStoreDiskRefusesWhatIsNoKey(t *testing.T) {
	s := diskServer(t, t.TempDir())
	s.st.update(func(d *data) error { d.Devices["pc"] = &Device{ID: "pc", Name: "Desk", Approved: true}; return nil })
	send := func(r proto.DiskReport) error { b, _ := json.Marshal(r); return s.storeDisk("pc", b) }
	if err := send(proto.DiskReport{Kind: "bitlocker", State: "on", All: true, Keys: []proto.DiskKey{{ID: "{" + strings.ToLower(idA) + "}", Key: keyA}}}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []proto.DiskKey{{ID: idB, Key: "hello"}, {ID: "x", Key: keyA}, {ID: idB, Key: strings.Replace(keyA, "110407", "110408", 1)}, {ID: idB}} {
		if send(proto.DiskReport{Kind: "bitlocker", State: "on", All: true, Keys: []proto.DiskKey{k}}) == nil {
			t.Errorf("%+v was accepted", k)
		}
	}
	if !openKeys(t, s.vault, "pc")[keyA] {
		t.Error("a refused report must not touch the stored key")
	}
	b, _ := s.db.snapshot()
	a, _ := os.ReadFile(filepath.Join(s.cfg.DataDir, "audit.jsonl"))
	if strings.Contains(string(b)+string(a), "110407") {
		t.Error("a key must never be in the database or the log")
	}
}

func TestWhenKeysAreReplacedAndPCsAsked(t *testing.T) {
	now := time.Now()
	k := []StoredKey{{ID: "a", Kind: "bitlocker", Viewed: now.Add(-time.Hour)}}
	if len(viewedKeys(k, now.Add(-2*time.Hour), now)) != 0 {
		t.Error("the person may still be typing the key")
	}
	if len(viewedKeys(k, now.Add(-time.Minute), now)) != 1 {
		t.Error("the PC is back, so the key can go")
	}
	if len(viewedKeys(k, now.Add(-48*time.Hour), now.Add(24*time.Hour))) != 1 {
		t.Error("after a day the key goes in any case")
	}
	k[0].Gone = now
	if len(viewedKeys(k, now, now)) != 0 || len(viewedKeys([]StoredKey{{ID: "f", Kind: "filevault", Viewed: now.Add(-time.Hour)}}, now, now)) != 0 {
		t.Error("only BitLocker keys in use are replaced")
	}
	if !diskDue(DiskRec{}, false, now) || diskDue(DiskRec{At: now.Add(-time.Hour), State: "on"}, true, now) || !diskDue(DiskRec{At: now.Add(-time.Hour), State: "restart"}, true, now) {
		t.Error("diskDue")
	}
	for _, d := range []Device{{Hello: &proto.Hello{Chassis: "server"}}, {Hello: &proto.Hello{Edition: "Microsoft Windows Server 2022 Standard"}}} {
		if !isServerPC(d) {
			t.Errorf("%+v is a server", d.Hello)
		}
	}
	if isServerPC(Device{Hello: &proto.Hello{Edition: "Windows 11 Pro", Chassis: "laptop"}}) {
		t.Error("a laptop is no server")
	}
}

func TestAKeyNeedsAFreshCode(t *testing.T) {
	s := diskServer(t, t.TempDir())
	s.vault.store("pc", "Desk", "bitlocker", []proto.DiskKey{{ID: idA, Key: keyA}}, true, false, false)
	_, ks := s.vault.list("pc")
	ask := func(until time.Duration) (int, string) {
		r := httptest.NewRequest("POST", "/x", strings.NewReader(`{"ref":"`+ks[0].Ref+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.SetPathValue("id", "pc")
		w := httptest.NewRecorder()
		s.handleDiskKey(w, r, &session{User: "admin", StepUpUntil: time.Now().Add(until)})
		return w.Code, w.Body.String()
	}
	if c, b := ask(stepUpWindow - 6*time.Minute); c != 428 || strings.Contains(b, "110407") {
		t.Errorf("a code from six minutes ago is too old: %d", c)
	}
	if _, ks := s.vault.list("pc"); !ks[0].Viewed.IsZero() {
		t.Error("a refused request is not a viewing")
	}
	if c, b := ask(stepUpWindow - time.Minute); c != 200 || !strings.Contains(b, keyA) {
		t.Errorf("with a fresh code: %d", c)
	}
}
