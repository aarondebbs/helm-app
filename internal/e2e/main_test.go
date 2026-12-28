package e2e

import (
	"os"
	"testing"

	"helm/internal/agent"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "helper" { // started by the agent of TestRealScreenGoesOn
		os.Exit(agent.RunHelper(os.Args[2:]))
	}
	os.Setenv("HELM_FIXTURES", "1")
	os.Exit(m.Run())
}
