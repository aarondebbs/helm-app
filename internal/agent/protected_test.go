package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSystemFoldersAreProtected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux and macOS lists")
	}
	base := t.TempDir()
	a, err := New(Config{Server: "https://x", DataDir: filepath.Join(base, "helm", "data"), ExePath: "/usr/local/bin/helm-agent"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(a.cfg.DataDir, 0o700)
	for _, p := range []string{"/", "/etc", "/usr", "/usr/lib", "/home", "/var", "/var/lib", "/bin", "/usr/local", "/usr/local/bin", "/usr/local/bin/helm-agent", "/opt", "/tmp",
		a.cfg.DataDir, filepath.Join(base, "helm"), base} {
		if a.checkNotProtected(p) == nil {
			t.Errorf("%s may be deleted", p)
		}
	}
	// a folder below a system folder, found on every machine these tests run on
	ents, _ := os.ReadDir("/usr/lib")
	for _, e := range ents {
		if e.IsDir() {
			if a.checkNotProtected("/usr/lib/"+e.Name()) == nil {
				t.Errorf("/usr/lib/%s may be deleted", e.Name())
			}
			break
		}
	}
	// through a link to the same place
	link := filepath.Join(base, "link")
	if err := os.Symlink("/usr", link); err != nil {
		t.Fatal(err)
	}
	if a.checkNotProtected(filepath.Join(link, "lib")) == nil {
		t.Error("/usr/lib may be deleted through a link")
	}
	// ordinary files and folders, and the link itself, stay deletable
	for _, p := range []string{link, filepath.Join(base, "photos"), "/home/someone/Documents", "/etc/some-app.conf", "/var/log/some-app", "/opt/some-app", "/usr/local/share/x"} {
		if err := a.checkNotProtected(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	args, _ := json.Marshal(map[string]string{"path": link})
	if _, err := a.cmdFileDelete(context.Background(), &cmdCtx{args: args}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("/usr/lib"); err != nil {
		t.Fatal("deleting a link followed it")
	}
}

func TestSystemFoldersOfWindowsAreProtected(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	a, err := New(Config{Server: "https://x", DataDir: filepath.Join(t.TempDir(), "data")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("SystemRoot")
	for _, p := range []string{root, filepath.Join(root, "System32"), filepath.Join(root, "System32", "drivers"), os.Getenv("ProgramFiles"), os.Getenv("ProgramData"), filepath.VolumeName(root) + `\Users`} {
		if a.checkNotProtected(p) == nil {
			t.Errorf("%s may be deleted", p)
		}
	}
	for _, p := range []string{filepath.Join(root, "Temp", "x"), filepath.Join(os.Getenv("ProgramFiles"), "Some App"), filepath.Join(t.TempDir(), "x")} {
		if err := a.checkNotProtected(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestMacListCoversTheFoldersOfAMac(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("paths of a Mac")
	}
	covered := func(p string) bool {
		for _, pp := range append(unixProtected("darwin"), systemTrees("darwin")...) {
			if inside(pp, p) {
				return true
			}
		}
		return false
	}
	for _, p := range []string{"/System", "/Applications", "/Users", "/Library", "/private", "/private/var", "/private/etc", "/usr", "/Volumes", "/System/Volumes/Data"} {
		if !covered(p) {
			t.Errorf("%s is not protected", p)
		}
	}
	if covered("/Applications/Some App.app") || covered("/Users/someone") {
		t.Error("too much is protected")
	}
}
