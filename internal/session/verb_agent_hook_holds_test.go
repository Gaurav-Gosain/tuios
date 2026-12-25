package session

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestAForwardedHookKnowsTheApprovals: a hook event that the daemon runs itself
// reads the daemon's own [agents.approvals], so a prompt that the Inbox may
// answer gets the longer limit there too. Without it such a hook always gives
// up after 500 ms.
func TestAForwardedHookKnowsTheApprovals(t *testing.T) {
	no := false
	d := &Daemon{}
	d.SetApprovalPolicy(ApprovalPolicyFromConfig(config.ApprovalsConfig{Enabled: []string{"claude"}, HoldPlans: &no}))
	hio, verr := d.peerHookIO(&connState{peerPID: os.Getpid()}, nil, true)
	if verr != nil {
		t.Fatal(verr)
	}
	if hio.Holds == nil {
		t.Fatal("the hook cannot ask if approvals are on")
	}
	for _, tc := range []struct {
		harness string
		plan    bool
		want    bool
	}{{"claude-code", false, true}, {"claude-code", true, false}, {"qwen", false, false}} {
		if got := hio.Holds(tc.harness, tc.plan); got != tc.want {
			t.Errorf("%s, plan %t: holds %t, want %t", tc.harness, tc.plan, got, tc.want)
		}
	}
}
