package agent

import (
	"context"
	"errors"
)

func unixHealth(ctx context.Context) (any, error) { return nil, errors.New("not a Mac or Linux PC") }
