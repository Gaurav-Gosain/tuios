package session

import "testing"

func TestHandoffResolvesShortHarnessBeforeRestoringClaim(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	t.Setenv("TUIOS_HARNESS_DIR", t.TempDir())
	d := &Daemon{ctx: t.Context(), manager: NewManager(), agentMatcher: newAgentMatcher(nil)}
	t.Cleanup(d.manager.Shutdown)

	var rec handoffSession
	roundTripJSON(t, handoffSession{
		ID: "session-1",
		State: &SessionState{
			Name: "work", CurrentWorkspace: 1,
			Windows: []WindowState{
				{ID: "gemini-1", Workspace: 1, AgentHarness: "gemini", AgentState: AgentStateWorking},
				{ID: "history-1", Workspace: 1, AgentSessionHarness: "claude", AgentSessionID: "previous"},
			},
		},
		Agents: map[string]handoffAgent{"gemini-1": {Source: AgentSourceReport}},
	}, &rec)
	if _, _, err := d.adoptSession(rec, nil, nil); err != nil {
		t.Fatal(err)
	}
	s := d.manager.GetSession("work")
	windows := s.GetState().Windows
	claim := s.agentClaimFor("gemini-1")
	if windows[0].AgentHarness != "gemini-cli" || claim.harness != "gemini-cli" || claim.source != AgentSourceReport {
		t.Errorf("adopted harness %q, claim %q from %q", windows[0].AgentHarness, claim.harness, claim.source)
	}
	if w := windows[1]; w.AgentSessionHarness != "claude-code" || w.AgentSessionID != "previous" || w.AgentHarness != "" {
		t.Errorf("adopted conversation %q for %q, active harness %q", w.AgentSessionID, w.AgentSessionHarness, w.AgentHarness)
	}

	report := func(params string) map[string]any {
		t.Helper()
		out, verr := d.verbSetAgentState(nil, []byte(params))
		if verr != nil {
			t.Fatal(verr)
		}
		return out.(map[string]any)
	}
	got := report(`{"session":"work","window":"gemini-1","harness":"gemini","state":"idle"}`)
	if got["applied"] != true || got["state"] != "idle" {
		t.Errorf("report from the same harness after adoption: %v", got)
	}
	got = report(`{"session":"work","window":"gemini-1","harness":"codex","state":"working"}`)
	if got["applied"] != false || got["reason"] != agentRefusedForeignHarness {
		t.Errorf("report from a different harness after adoption: %v", got)
	}
	if w := s.GetState().Windows[0]; w.AgentState != AgentStateIdle || w.AgentHarness != "gemini-cli" {
		t.Errorf("state %s and harness %q after the refused report", w.AgentState.Name(), w.AgentHarness)
	}
}

func TestGetAgentStateAfterLegacyHandoff(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	t.Setenv("TUIOS_HARNESS_DIR", t.TempDir())
	d := &Daemon{ctx: t.Context(), manager: NewManager(), agentMatcher: newAgentMatcher(nil)}
	t.Cleanup(d.manager.Shutdown)

	var rec handoffSession
	roundTripJSON(t, handoffSession{
		ID: "session-1",
		State: &SessionState{
			Name: "work", CurrentWorkspace: 1,
			Windows: []WindowState{
				{ID: "active", Workspace: 1, AgentHarness: "codex", AgentState: AgentStateWorking},
				{ID: "past", Workspace: 1, AgentSessionHarness: "codex", AgentSessionID: "previous"},
			},
		},
	}, &rec)
	if _, _, err := d.adoptSession(rec, nil, nil); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"active": "codex", "past": ""} {
		out, verr := d.verbGetAgentState(nil, []byte(`{"session":"work","window":"`+id+`"}`))
		if verr != nil {
			t.Fatal(verr)
		}
		if got := out.(map[string]any)["harness_id"]; got != want {
			t.Errorf("window %s: harness_id = %q, want %q", id, got, want)
		}
	}
}
