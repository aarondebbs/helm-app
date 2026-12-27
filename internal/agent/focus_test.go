package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFocusOneLine(t *testing.T) {
	for in, want := range map[string]string{"x\ny": "x y", "a\x00b\u202Ec\t d ": "abc d", "Ġgantija": "Ġgantija"} {
		if got := oneLine(in, 80); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if n := len([]rune(oneLine(strings.Repeat("é", 500), 80))); n != 80 {
		t.Errorf("a long name keeps %d characters", n)
	}
}

// The helper runs only while somebody asks, and a new question starts it again.
func TestFocusWatch(t *testing.T) {
	if os.Getenv("HELM_FIXTURES") != "1" {
		t.Skip("needs the sample helper")
	}
	var w focusWatch
	ask := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if f, err := w.get(ctx); err != nil || f.App != "Microsoft Excel" {
			t.Fatalf("%+v %v", f, err)
		}
	}
	ask()
	w.mu.Lock()
	first := w.running
	w.mu.Unlock()
	ask()
	w.mu.Lock()
	if w.running != first || first == nil {
		t.Error("a second question started another helper")
	}
	w.asked = time.Now().Add(-time.Hour)
	w.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		w.mu.Lock()
		over := w.running == nil
		w.mu.Unlock()
		if over {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the helper goes on although nobody asks")
		}
	}
	ask()
}
