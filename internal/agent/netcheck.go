package agent

import (
	"context"
	"errors"

	"helm/internal/netscan"
)

// cmdNetCheck tells the server whether routers, printers and other devices near this PC answer.
func (a *Agent) cmdNetCheck(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct{ Targets []netscan.Target }
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	if len(args.Targets) == 0 || len(args.Targets) > netscan.MaxTargets {
		return nil, errors.New("nothing to check, or too much")
	}
	return netscan.Check(ctx, args.Targets), nil
}
