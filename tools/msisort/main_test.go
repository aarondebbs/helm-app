package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The package of a small product with tables that are out of order, as wixl and msibuild write them.
func TestSortTables(t *testing.T) {
	for _, tool := range []string{"wixl", "msibuild", "msiinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs msitools and wixl")
		}
	}
	dir := t.TempDir()
	exe, msi := filepath.Join(dir, "x.exe"), filepath.Join(dir, "x.msi")
	if err := os.WriteFile(exe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	wxs, _ := filepath.Abs("../../installer/server.wxs")
	if out, err := exec.Command("wixl", "-a", "x64", "-D", "VERSION=1.2.3", "-D", "ServerExe="+exe, "-o", msi, wxs).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, name := range []string{"SvcRecovery", "AclData", "Upgrade", "AclProgram", "Condition"} {
		q := "INSERT INTO `CustomAction` (`Action`,`Type`,`Source`,`Target`) VALUES ('" + name + "',3170,'TARGETDIR','" + name + ".exe')"
		if out, err := exec.Command("msibuild", msi, "-q", q).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	rows := func() []string {
		out, err := exec.Command("msiinfo", "export", msi, "CustomAction").Output()
		if err != nil {
			t.Fatal(err)
		}
		l := strings.Split(string(out), "\n")
		slices.Sort(l)
		return l
	}
	before := rows()
	b, _ := os.ReadFile(msi)
	size := len(b)
	if _, err := sortTables(b); err != nil {
		t.Fatal(err)
	}
	if len(b) != size {
		t.Error("the size changed")
	}
	if again, err := sortTables(b); err != nil || len(again) > 0 {
		t.Errorf("the second time: %v %v", again, err)
	}
	if err := os.WriteFile(msi, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, rows()) {
		t.Errorf("the rows changed: %v", rows())
	}
	if _, err := sortTables([]byte("not a package")); err == nil {
		t.Error("accepted something else")
	}
	if _, err := sortTables(b[:size/2]); err == nil {
		t.Error("accepted half a package")
	}
}
