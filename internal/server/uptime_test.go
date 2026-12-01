package server

import "testing"

func TestStripFor(t *testing.T) {
	today := int32(20000)
	days := []dayCount{{Day: today - 3, Up: 1440}, {Day: today - 2, Up: 1400, Down: 40}, {Day: today - 1, Up: 100, Down: 1340}, {Day: today, Up: 5}}
	got := stripFor(days, today)
	if len(got) != uptimeDays {
		t.Fatalf("length %d", len(got))
	}
	if got[uptimeDays-4:] != "udxu" {
		t.Fatalf("last four = %q, want udxu", got[uptimeDays-4:])
	}
	if got[0] != 'n' {
		t.Fatalf("a day with no data should be n, got %q", got[0])
	}
}

func TestAddSampleKeepsThirtyDays(t *testing.T) {
	var days []dayCount
	for d := int32(0); d < 45; d++ {
		days = addSample(days, d, true)
		days = addSample(days, d, false)
	}
	if len(days) != uptimeDays || days[len(days)-1].Day != 44 || days[len(days)-1].Up != 1 || days[len(days)-1].Down != 1 {
		t.Fatalf("got %d days, last %+v", len(days), days[len(days)-1])
	}
}
