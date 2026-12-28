package agent

import (
	"context"
	"math"
	"time"

	"helm/internal/direct"
)

// cmdRouteCheck tells the server whether its UDP port for remote screens can be reached from here.
func (a *Agent) cmdRouteCheck(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct{ Addr string }
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	d, seen, err := direct.Probe(ctx, args.Addr)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ms": max(.1, math.Round(d.Seconds()*10000)/10), "seen": seen.String()}, nil
}
