package session

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestAgentFixtureLeavesCheckoutAlone(t *testing.T) {
	repo := testutil.GitRepo(t)
	t.Chdir(repo)
	d, sp := startTestDaemon(t)
	agent := startBlockedAgent(t, d, sp, "grant", "claude-code", "approve")
	d.awaitCheckpoints(t.Context(), map[string]agentPane{agent.window: {}})
	if refs := testutil.Git(t, repo, "for-each-ref", "refs/tuios"); refs != "" {
		t.Fatalf("the fixture wrote checkpoints in its caller's repository: %s", refs)
	}
}
