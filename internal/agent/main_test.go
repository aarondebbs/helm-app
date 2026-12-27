package agent

import (
	"os"
	"testing"
)

// The test-suite drives the development fixtures, not the real Linux implementations.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "helper" { // started by launchHelper in the signed-in session, see TestLockedScreen
		os.Exit(RunHelper(os.Args[2:]))
	}
	os.Setenv("HELM_FIXTURES", "1")
	os.Exit(m.Run())
}
