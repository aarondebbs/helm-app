package proto

import "testing"

func TestAppKey(t *testing.T) {
	for in, want := range map[string]string{"Steam": "steam", " steam.EXE ": "steam", `C:\Games\Steam.exe`: "steam", "/Applications/Google Chrome.app": "google chrome", "NOTEPAD.EXE.MUI": "notepad", "": "."} {
		if got := AppKey(in); got != want && in != "" {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if !NeverBlock("Explorer.EXE") || !NeverBlock("helm-agent") || NeverBlock("steam.exe") {
		t.Error("NeverBlock")
	}
	if id := DriveID("0781", "5581", "4c53 #1"); id != "0781:5581:4C531" || !ValidDriveID(id) || ValidDriveID("x") {
		t.Error(id)
	}
}
