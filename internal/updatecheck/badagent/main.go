// Command badagent is an update that passes the self-check and then does not work. For update_real_test.go.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"

	"helm/internal/agent"
)

var version, mode string

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	switch mode {
	case "crash": // stops soon after its start, the way a program with a fault in a feature does
		_ = agent.RunService(agent.ServiceName, func(context.Context) { guard(); os.Exit(3) })
		guard() // not Windows
		os.Exit(3)
	case "mute": // runs, but never gets through to the server, and does not notice
		_ = agent.RunService(agent.ServiceName, func(ctx context.Context) { <-ctx.Done() })
	}
	os.Exit(4) // "dead": does not even get as far as the guard
}

func guard() {
	if agent.GuardUpdate(agent.DefaultDataDir(), version, log.New(io.Discard, "", 0)) {
		os.Exit(1)
	}
}
