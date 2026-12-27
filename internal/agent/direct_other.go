//go:build !windows

package agent

// allowDirect has nothing to do here: these systems let the answers to our own packets in.
func (a *Agent) allowDirect(lo, hi uint16) func() { return func() {} }
