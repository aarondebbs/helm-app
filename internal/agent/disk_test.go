package agent

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

func TestFileVaultOutput(t *testing.T) {
	for _, c := range []struct{ status, deferral, state string }{
		{"FileVault is Off.", "Not found.", proto.DiskOff},
		{"FileVault is Off.\nDeferred enablement appears to be active for user 'anna'.", "", proto.DiskWaiting},
		{"FileVault is Off.", "Defer = 1;\nUserName = anna;", proto.DiskWaiting},
		{"FileVault is On.", "Not found.", proto.DiskOn},
		{"FileVault is On.\nEncryption in progress: Percent completed = 42", "", proto.DiskEncrypting},
		{"FileVault is Off.\nDecryption in progress: Percent completed = 7", "", proto.DiskDecrypting},
		{"", "", proto.DiskUnknown},
	} {
		if st, pct := parseFVStatus(c.status, c.deferral); st != c.state || (st == proto.DiskEncrypting && pct != 42) {
			t.Errorf("%q: %s %d", c.status, st, pct)
		}
	}
	pl := "<dict>\n\t<key>EnabledUser</key>\n\t<string>anna</string>\n\t<key>RecoveryKey</key>\n\t<string>ABCD-1234-EFGH-5678-IJKL-9012</string>\n</dict>"
	if k := parseFVPlist([]byte(pl)); k != "ABCD-1234-EFGH-5678-IJKL-9012" {
		t.Errorf("key %q", k)
	}
}

func TestBitLockerErrorsHideTheKeys(t *testing.T) {
	_, err := parseBitLocker(`WARNING {"ok":true,"report":{"keys":[{"id":"x","key":"110000-110407"}]}}`)
	if err == nil || strings.Contains(err.Error(), "110407") {
		t.Errorf("%v", err)
	}
}

// Without a server nobody confirms the key, so nothing may be encrypted and the key made for it goes away again.
func TestNothingIsEncryptedWithoutAStoredKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses the stand-in for BitLocker")
	}
	a, err := New(Config{Server: "https://x", DataDir: t.TempDir()}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := a.cmdDiskEncrypt(ctx, &cmdCtx{a: a, progress: func(string) {}}); err == nil {
		t.Fatal("it must fail")
	}
	r, _ := a.bitLocker(context.Background(), "state", nil)
	if r.State != proto.DiskOff || len(r.Keys) != 0 {
		t.Errorf("%+v", r)
	}
}

// HELM_REAL_DISK=1 works on real encryption: on Windows on the drive in HELM_TEST_DRIVE (a virtual disk that the
// disk-check workflow makes), on a Mac on the Mac itself. For throwaway machines only.
func TestDiskForReal(t *testing.T) {
	if os.Getenv("HELM_REAL_DISK") == "" {
		t.Skip("set HELM_REAL_DISK=1 on a throwaway machine")
	}
	t.Setenv("HELM_FIXTURES", "")
	a, err := New(Config{Server: "https://x", DataDir: t.TempDir()}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if runtime.GOOS != "windows" {
		r, err := a.diskState(ctx)
		b, _ := json.Marshal(r)
		t.Logf("%s %v", b, err)
		if err != nil || (runtime.GOOS == "darwin" && r.State != proto.DiskOff && r.State != proto.DiskOn) {
			t.Error("the state could not be read")
		}
		if runtime.GOOS == "darwin" && r.CanTurn {
			out, err := a.fileVaultOn(ctx)
			t.Logf("turning on: %v %v", out, err)
			st, _ := exec.Command("fdesetup", "status").CombinedOutput()
			df, _ := exec.Command("fdesetup", "showdeferralinfo").CombinedOutput()
			t.Logf("status: %s\ndeferral: %s", st, df)
			if err == nil {
				if r, _ := a.diskState(ctx); r.State != proto.DiskWaiting {
					t.Errorf("state %s after turning it on", r.State)
				}
			}
		}
		return
	}
	show := func(what string, r proto.DiskReport, err error) proto.DiskReport {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		for i := range r.Keys {
			k, ok := proto.CleanDiskKey(proto.DiskBitLocker, r.Keys[i])
			if !ok {
				t.Errorf("%s: key %d is not in the expected form", what, i)
			}
			r.Keys[i] = k
		}
		t.Logf("%s: state %s, %d%%, %d keys, can turn on %v, %s", what, r.State, r.Percent, len(r.Keys), r.CanTurn, r.Why)
		return r
	}
	r, err := a.bitLocker(ctx, "state", nil)
	r = show("before", r, err)
	if want := os.Getenv("HELM_WANT_STATE"); want != "" && r.State != want {
		t.Fatalf("state %s, want %s", r.State, want)
	}
	if r.State != proto.DiskOn {
		return
	}
	before := r
	r, err = a.bitLocker(ctx, "add", nil)
	r = show("add", r, err)
	added := newKeys(before, r)
	if len(added) != 1 || len(r.Keys) != len(before.Keys)+1 {
		t.Fatalf("added %d", len(added))
	}
	r, err = a.bitLocker(ctx, "drop", []string{before.Keys[0].ID})
	r = show("drop", r, err)
	if len(r.Keys) != len(before.Keys) || len(newKeys(proto.DiskReport{Keys: r.Keys}, before)) != 1 {
		t.Error("the old key is still there")
	}
	if f := os.Getenv("HELM_KEY_FILE"); f != "" { // the workflow locks the drive and opens it with this key
		for _, k := range r.Keys {
			if k.ID == added[0] {
				if err := os.WriteFile(f, []byte(k.Key), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
