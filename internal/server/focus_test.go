package server

import (
	"testing"
	"time"
)

func TestFocusLooks(t *testing.T) {
	var f focusLooks
	t0 := time.Now()
	if !f.fresh("a", "pc", t0) || f.fresh("a", "pc", t0.Add(time.Second)) || f.fresh("a", "pc", t0.Add(9*time.Minute)) {
		t.Error("one open page is not one look")
	}
	if !f.fresh("b", "pc", t0) || !f.fresh("a", "other", t0) {
		t.Error("another person or PC is a look of its own")
	}
	if !f.fresh("a", "pc", t0.Add(30*time.Minute)) {
		t.Error("coming back later is a new look")
	}
}
