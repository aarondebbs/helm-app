package agent

import (
	"context"
	"os"
	"testing"
	"time"

	"helm/internal/ws"
)

func TestRealScreen(t *testing.T) {
	path := os.Getenv("HELM_REAL_SCREEN")
	if path == "" {
		t.Skip("set HELM_REAL_SCREEN to the path of HelmIO to capture this Mac's own screen")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mio, err := startMacIO(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer mio.stop()
	mio.send("chk")
	select {
	case st := <-mio.check:
		t.Logf("screen recording allowed %v, accessibility allowed %v", st[0], st[1])
		if !st[0] {
			t.Skip("this Mac does not allow screen recording here")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("HelmIO did not answer")
	}
	realScreen(t, func(ctx context.Context, c *ws.Conn, in chan InputMsg) {
		s := newMacSession(c, mio, true)
		defer s.st.Close()
		s.loop(ctx, in)
	})
}
