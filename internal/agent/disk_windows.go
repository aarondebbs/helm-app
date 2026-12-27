package agent

import (
	"context"
	"errors"

	"helm/internal/proto"
)

var errNotHere = errors.New("not on Windows")

func (a *Agent) fileVaultState(ctx context.Context) (proto.DiskReport, error) {
	return proto.DiskReport{}, errNotHere
}
func (a *Agent) fileVaultOn(ctx context.Context) (any, error) { return nil, errNotHere }
func askFileVault(ctx context.Context, key string) string     { return "unknown" }
func linuxDiskState(ctx context.Context) (proto.DiskReport, error) {
	return proto.DiskReport{}, errNotHere
}

func fakeBitLocker(a *Agent, act string, ids []string) string { return "" }
