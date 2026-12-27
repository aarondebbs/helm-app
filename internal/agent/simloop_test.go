//go:build !windows

package agent

import (
	"context"

	"helm/internal/ws"
)

func simLoop(ctx context.Context, c *ws.Conn, mio *macIO, in <-chan InputMsg) {
	s := newMacSession(c, mio, false)
	defer s.st.Close()
	s.loop(ctx, in)
}
