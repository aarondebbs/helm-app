package agent

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"helm/internal/proto"
)

// The tests named ForReal block a real disk and close a real program. They only run on throwaway machines, started by the
// control-check workflow.
func realControl(t *testing.T) context.Context {
	t.Helper()
	if os.Getenv("HELM_REAL_CONTROL") != "1" {
		t.Skip("only on a throwaway machine")
	}
	t.Setenv("HELM_FIXTURES", "") // the package's tests use sample data otherwise
	return t.Context()
}

// useRealDrive runs a drive through everything a plan can ask. canWrite tries to write a file to it.
func useRealDrive(t *testing.T, sys usbSystem, id string, canWrite, canRead func() bool) {
	ctx := t.Context()
	a, err := New(Config{Server: "https://x", DataDir: t.TempDir()}, log.New(os.Stderr, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	a.control.sys = sys
	a.control.tell = func(title, text string) error { t.Logf("told: %s", title); return nil }
	settle := func(what string, p proto.ControlPolicy, write, read bool) {
		t.Helper()
		a.setControl(p)
		end := time.Now().Add(40 * time.Second)
		for {
			a.controlPass(ctx)
			w, r := canWrite(), canRead()
			if w == write && r == read {
				t.Logf("%s: write %v, read %v, as wanted", what, w, r)
				return
			}
			if time.Now().After(end) {
				l, err := sys.list(ctx)
				t.Fatalf("%s: write %v (want %v), read %v (want %v); drives %+v %v; held %+v; events %+v", what, w, write, r, read, l, err, a.control.held, a.self.pending)
			}
			time.Sleep(time.Second)
		}
	}
	settle("no rules", proto.ControlPolicy{}, true, true)
	settle("blocked", proto.ControlPolicy{USB: proto.USBBlock}, false, false)
	settle("approved", proto.ControlPolicy{USB: proto.USBBlock, Drives: []string{id}}, true, true)
	settle("read only", proto.ControlPolicy{USB: proto.USBRead}, false, true)
	settle("blocked after read only", proto.ControlPolicy{USB: proto.USBBlock}, false, false)
	settle("read only after blocked", proto.ControlPolicy{USB: proto.USBRead}, false, true)
	a.controlRelease(ctx)
	settle("released", proto.ControlPolicy{}, true, true)
	if len(a.control.held) != 0 {
		t.Fatalf("still held: %+v", a.control.held)
	}
}

func closeRealProgram(t *testing.T, rule string, start func() *exec.Cmd) {
	a, _ := New(Config{Server: "https://x", DataDir: t.TempDir()}, log.New(io.Discard, "", 0))
	a.control.tell = func(title, text string) error { return nil }
	a.setControl(proto.ControlPolicy{Apps: []string{rule}})
	a.controlPass(t.Context())
	cmd := start()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	defer cmd.Process.Kill()
	time.Sleep(300 * time.Millisecond)
	began := time.Now()
	a.controlPass(t.Context())
	t.Logf("one look at all programs took %v", time.Since(began))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s still runs; events %+v", rule, a.self.pending)
	}
	if len(a.self.pending) != 1 {
		t.Fatalf("events %+v", a.self.pending)
	}
	t.Log(a.self.pending[0].Detail)
}

func tryWrite(dir string) bool {
	f := filepath.Join(dir, "helm-test.txt")
	if os.WriteFile(f, []byte("x"), 0o644) != nil {
		return false
	}
	_ = os.Remove(f)
	return true
}

// TestControlSleeper is the program TestControlProgramForReal starts.
func TestControlSleeper(t *testing.T) {
	if os.Getenv("HELM_SLEEPER") == "1" {
		time.Sleep(time.Minute)
	}
}
