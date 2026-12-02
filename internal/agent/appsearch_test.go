package agent

import "testing"

func TestParseWingetSearch(t *testing.T) {
	out := "Name                      Id                          Version        Match      Source\n" +
		"---------------------------------------------------------------------------------------\n" +
		"Google Chrome             Google.Chrome               131.0.6778.86  Tag: chrome winget\n" +
		"Chromium                  Hibbiki.Chromium            1.2.3                     winget\n"
	hits := parseWingetSearch(out)
	if len(hits) != 2 || hits[0].ID != "Google.Chrome" || hits[0].Name != "Google Chrome" || hits[1].ID != "Hibbiki.Chromium" || hits[0].Source != "winget" {
		t.Fatalf("got %+v", hits)
	}
	if parseWingetSearch("No package found matching input criteria.") != nil {
		t.Fatal("expected nil when there is no table")
	}
}

func TestAppQueryRejectsBadInput(t *testing.T) {
	for _, q := range []string{"", "-rf", "a;b", "x\ny"} {
		if reAppQuery.MatchString(q) {
			t.Errorf("%q should be rejected", q)
		}
	}
	if !reAppQuery.MatchString("visual studio code") {
		t.Error("plain names must pass")
	}
}
