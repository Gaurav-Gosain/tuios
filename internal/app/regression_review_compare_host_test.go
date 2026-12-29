package app

import "testing"

func TestReviewCompareUsesTheLinkedAttemptPane(t *testing.T) {
	for _, local := range []string{"here", "api-1"} {
		m, f := reviewOS(t)
		m.SessionName = local
		m.Windows[0].AgentHarness = "codex"
		for _, host := range []string{"other", "build"} {
			m.FederationHosts = append(m.FederationHosts, FederationHost{
				Name: host, Sessions: []FederationSession{{
					Name: "api-1", Agents: []FederationAgent{{ID: host + "-pane"}},
				}},
			})
		}
		f.fan = runningFan()
		f.diff["window"] = "original"
		load := m.openReviewOn("build", "api-2", "original", "agent")
		m.applyReviewDiff(load().(ReviewDiffMsg))
		comparison, _ := openCompare(t, m)
		m.applyReviewCompare(comparison)
		m.ReviewCompareMove(-1)
		m.ReviewCompareOpen()()
		last := f.calls[len(f.calls)-1]
		if last.verb != "review-diff" || last.params["session"] != "api-1" || last.params["window"] != "build-pane" {
			t.Fatalf("With local session %q, Review sent %s %v.", local, last.verb, last.params)
		}
		if m.reviewAgentWindow("api-2") != "original" {
			t.Fatal("Review lost the original pane.")
		}
		m.CloseReview()
		if m.reviewAgentWindow(local) != m.Windows[0].ID {
			t.Fatal("Review lost the local agent.")
		}
	}
}
