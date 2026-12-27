package agent

import (
	"testing"
	"time"
)

func TestIdleTimeOnWindows(t *testing.T) {
	a := idleTime()
	time.Sleep(1200 * time.Millisecond)
	b := idleTime()
	t.Logf("idle for %v, then %v", a, b)
	if b < time.Second && b >= a {
		t.Error("the idle time does not grow")
	}
}

// The question goes away at once when the administrator does not wait for the answer, and when the request is over.
func TestIdleQuestionCloses(t *testing.T) {
	sig := helperSignals{now: make(chan struct{}), start: make(chan struct{}), gone: make(chan struct{})}
	time.AfterFunc(time.Second, func() { close(sig.now) })
	t0 := time.Now()
	if ok, skipped := askConsent(20*time.Second, sig); !ok || !skipped {
		t.Errorf("ok=%v skipped=%v", ok, skipped)
	}
	if d := time.Since(t0); d > 1900*time.Millisecond {
		t.Errorf("the question stayed for %v", d)
	}
}
