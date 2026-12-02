package agent

import "testing"

func TestCleanProgramName(t *testing.T) {
	for _, ok := range []string{"7-Zip 23.01 (x64)", "Microsoft Visual C++ 2015-2022 Redistributable (x64) - 14.38.33135", "Zoom Workplace (64-bit)"} {
		if got, err := cleanProgramName("  " + ok + " "); err != nil || got != ok {
			t.Errorf("%q: got %q, %v", ok, got, err)
		}
	}
	long := make([]byte, 201)
	for i := range long {
		long[i] = 'a'
	}
	for _, bad := range []string{"", "   ", "a\nb", "a\x00b", string(long)} {
		if _, err := cleanProgramName(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}
