package agent

import (
	"context"
	"os"
	"runtime"
	"testing"

	"helm/internal/ws"
)

func TestRealScreen(t *testing.T) {
	if os.Getenv("HELM_REAL_SCREEN") == "" {
		t.Skip("set HELM_REAL_SCREEN=1 to capture this PC's own screen")
	}
	realScreen(t, func(ctx context.Context, c *ws.Conn, in chan InputMsg) {
		runtime.LockOSThread()
		captureLoop(ctx, c, in, true)
	})
}
