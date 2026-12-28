package agent

import "context"

func macAppVersion() string                                     { return "" }
func (a *Agent) macAppLoop(ctx context.Context)                 {}
func (a *Agent) syncMacApp(context.Context, bool) (bool, error) { return false, nil }
