package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Scripts that start at the same moment must each run their own text. They used to share one temporary file on Windows,
// where the clock that named it moves in steps, so one check ran another one's script or half of it.
func TestScriptsAtTheSameTime(t *testing.T) {
	a := &Agent{}
	a.cfg.DataDir = t.TempDir()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := fmt.Sprintf("script-%d", i)
			<-start
			res, err := a.runScript(context.Background(), scriptOpts{shell: "powershell", script: "echo " + want + strings.Repeat("\n# filler", 50*i), timeout: 2 * time.Minute})
			if err != nil || strings.TrimSpace(res.Stdout) != want {
				t.Errorf("%s: got %q, exit %d, err %v, %.200s", want, res.Stdout, res.ExitCode, err, res.Stderr)
			}
		}()
	}
	close(start)
	wg.Wait()
}
