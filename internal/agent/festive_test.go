package agent

import (
	"strings"
	"testing"
	"time"
)

func TestFestive(t *testing.T) {
	for day, want := range map[string]bool{
		"2026-11-30T23:59:59": false, "2026-12-01T00:00:00": true, "2026-12-25T12:00:00": true, "2026-12-31T23:59:59": true,
		"2027-01-01T00:00:00": true, "2027-01-06T23:59:59": true, "2027-01-07T00:00:00": false, "2027-06-15T12:00:00": false,
	} {
		d, err := time.ParseInLocation("2006-01-02T15:04:05", day, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		if got := festive(d); got != want {
			t.Errorf("festive(%s) = %v", day, got)
		}
	}
	for _, p := range []string{panelPage, chatPage} {
		if g := festivePage(p); strings.Count(g, "xmas") < 2 || strings.Count(g, "</head>") != 1 {
			t.Error("the page did not get its lights")
		}
	}
}
