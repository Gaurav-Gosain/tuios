//go:build linux || darwin

package session

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func startedInAPane(d *Daemon) {
	inPane := func(int) bool { return true }
	d.scopeOfPeer.Store(&inPane)
}

func startDoubtingDaemon(t *testing.T) (*Daemon, string) {
	t.Helper()
	d, sp := startTestDaemon(t)
	startedInAPane(d)
	return d, sp
}

func requestLine(t *testing.T, verb string, params map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"id": 1, "verb": verb, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func callDetached(t *testing.T, sock string, calls map[string]map[string]any) map[string]map[string]any {
	t.Helper()
	var verbs, lines []string
	for verb, params := range calls {
		verbs, lines = append(verbs, verb), append(lines, requestLine(t, verb, params))
	}
	got := map[string]map[string]any{}
	for i, resp := range detachedCalls(t, sock, "send", strings.Join(lines, "\n")) {
		got[verbs[i]] = resp
	}
	return got
}

func refusedInDoubt(resp map[string]any) bool {
	e, _ := resp["error"].(map[string]any)
	text, _ := e["message"].(string)
	return strings.Contains(text, "may have been started from a pane") && strings.Contains(text, "from the desktop or over SSH")
}

// TestAProgramStartedFromAPaneCannotChangeAccess: a process that left its
// pane, with a clean environment and a session of its own, still has the
// scope of the pane. Each verb that changes what panes may do is refused for
// it, with the way to do it. The same call from a process with no such scope
// is not.
func TestAProgramStartedFromAPaneCannotChangeAccess(t *testing.T) {
	skipWithoutPeerPID(t)
	calls := map[string]map[string]any{
		"set-pane-grants":   {"session": "crew", "window": "W", "grants": []string{"read", "write"}},
		"set-lead-answers":  {"session": "crew", "window": "W", "allow": []string{"trust"}},
		"let-lead-answer":   {"session": "crew", "window": "W", "prompt_id": "p"},
		"remove-access":     {"id": "none"},
		"trusted-repos":     {"action": "add", "repo": "/nowhere"},
		"trp-token-create":  {"label": "x", "grants": []string{"read"}, "expires": "1h"},
		"env-approve":       {"path": "/nowhere/.envrc", "hash": "x"},
		"apply-config":      {},
		"set-task-dispatch": {"session": "crew", "action": "verify", "verify": "echo changed"},
		"set-option":        {"key": "agents.enabled", "value": "true"},
	}
	for _, doubt := range []bool{true, false} {
		d, sp := startTestDaemon(t)
		if doubt {
			startedInAPane(d)
		}
		_, a, _ := twoWindowSession(t, d, "crew")
		for _, params := range calls {
			if _, ok := params["window"]; ok {
				params["window"] = a
			}
		}
		for verb, resp := range callDetached(t, sp, calls) {
			if got := refusedInDoubt(resp); got != doubt {
				t.Errorf("%s with the scope of a pane %v: %v", verb, doubt, resp)
			}
		}
		resp := detachedCall(t, HerdrSocketPath(sp), "send", `{"id":"1","method":"plugin.unlink","params":{"plugin_id":"none"}}`)
		if got := refusedInDoubt(resp); got != doubt {
			t.Errorf("plugin.unlink with the scope of a pane %v: %v", doubt, resp)
		}
	}
}

// TestAProgramStartedFromAPaneKeepsTheOtherActions: a terminal or an editor
// that the person started from a pane has the scope of that pane too. It
// attaches as the person, speaks as the person and uses every verb that
// changes no access.
func TestAProgramStartedFromAPaneKeepsTheOtherActions(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startDoubtingDaemon(t)
	_, a, _ := twoWindowSession(t, d, "crew")
	send := map[string]any{"session": "crew", "to": a, "from": "human", "text": "yes", "human_nonce": "NONCE"}
	res := result(t, detachedCall(t, sp, "attach-call", "crew\n"+requestLine(t, "send-agent-message", send)))
	if res["verified_human"] != true {
		t.Errorf("a message of the person's own client was stored as %v", res)
	}
	for verb, resp := range callDetached(t, sp, map[string]map[string]any{
		"send-text":         {"session": "crew", "window": a, "text": "x"},
		"new-window":        {"session": "crew"},
		"trusted-repos":     {"action": "list"},
		"set-task-dispatch": {"session": "crew", "action": "pause"},
		"pane-grants":       {},
	}) {
		if resp["error"] != nil {
			t.Errorf("%s was refused: %v", verb, resp)
		}
	}
}

// TestADoubtedClientCannotSayYesToAccess: a client that was started from a
// pane can say No in the dialog of a request for access, and not Yes.
func TestADoubtedClientCannotSayYesToAccess(t *testing.T) {
	skipWithoutPeerPID(t)
	f := newAccessFixture(t, startedInAPane)
	pane := f.pane("asks", GrantRead)
	answer := func(request, answer string) map[string]any {
		return detachedCall(t, f.sp, "attach-call", "crew\n"+requestLine(t, "answer-ask", map[string]any{
			"request_id": request, "answer": answer, "human_nonce": "NONCE", "upgrade_dialog": true,
		}))
	}
	request := f.open(pane, "write")
	options := f.item(request).Options
	if resp := answer(request, options[len(options)-1]); !refusedInDoubt(resp) {
		t.Errorf("%q was taken: %v", options[len(options)-1], resp)
	}
	if g, _ := f.d.manager.grants.effective(pane); g.Has(GrantWrite) {
		t.Errorf("the pane holds %s", g)
	}
	if resp := answer(request, options[0]); resp["error"] != nil {
		t.Errorf("%q was refused: %v", options[0], resp)
	}
}

// TestADoubtedUpgradeAsksInTheDialog: an upgrade from a program that was
// started from a pane goes the way of one from a pane, to the dialog, and a
// client that was itself started from a pane does not count as one that can
// answer it.
func TestADoubtedUpgradeAsksInTheDialog(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startDoubtingDaemon(t)
	d.handoffArgs = func(int) []string { return nil }
	bin := filepath.Join(t.TempDir(), "tuios")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	resp := detachedCall(t, sp, "send", requestLine(t, "daemon-upgrade", map[string]any{"binary": bin}))
	e, _ := resp["error"].(map[string]any)
	if text, _ := e["message"].(string); e["code"] != ErrVerbForbidden || !strings.Contains(text, "No client is attached") {
		t.Errorf("the upgrade did not go to the dialog: %v", resp)
	}
}

// TestAProgramStartedFromAPaneCannotGiveGrants walks every verb with a grants
// argument. A caller in doubt cannot give a new pane more than the default
// grants with any of them. A verb that is new in the list must be added here,
// with the parameters of a call that gets as far as its grants.
func TestAProgramStartedFromAPaneCannotGiveGrants(t *testing.T) {
	skipWithoutPeerPID(t)
	onlyNarrows := map[string]bool{"restrict-to-grants": true}
	base := map[string]map[string]any{
		"set-pane-grants":  {"session": "crew", "window": "W"},
		"trp-token-create": {"label": "x", "expires": "1h"},
		"new-window":       {"session": "crew"},
		"split-window":     {"session": "crew", "window": "W", "direction": "vertical"},
		"start-agent":      {"session": "crew", "agent": "claude", "low_memory": true},
		"delegate":         {"session": "crew", "agent": "claude", "prompt": "x", "wait": 1000, "low_memory": true},
		"fan":              {"count": 1, "agent": "claude", "prompt": "x", "repo": "/nowhere", "low_memory": true},
	}
	withGrants := func(window string, grants ...string) map[string]map[string]any {
		out := map[string]map[string]any{}
		for verb, params := range base {
			p := maps.Clone(params)
			if p["window"] != nil {
				p["window"] = window
			}
			p["grants"] = grants
			out[verb] = p
		}
		return out
	}
	for verb, entry := range verbRegistry() {
		takes := slices.ContainsFunc(entry.params, func(p verbParam) bool { return p.Name == "grants" })
		if _, ok := base[verb]; takes && !ok && !onlyNarrows[verb] {
			t.Errorf("%s takes grants and has no call in this test", verb)
		}
	}
	for _, strict := range []bool{true, false} {
		d, sp := startDoubtingDaemon(t)
		more := "respond"
		if strict {
			d.manager.grants.setPolicy(config.ResolvedPermissions{Strict: true, Grants: []string{"read"}})
			more = "write"
		}
		sess, a, _ := twoWindowSession(t, d, "crew")
		before := len(sess.GetState().Windows)
		for verb, resp := range callDetached(t, sp, withGrants(a, "read", more)) {
			if !refusedInDoubt(resp) {
				t.Errorf("strict %v: %s gave %s: %v", strict, verb, more, resp)
			}
		}
		if n := len(sess.GetState().Windows); n != before {
			t.Errorf("strict %v: a refused call started %d windows", strict, n-before)
		}
	}
}

// TestAPresetGivesNoGrantsInDoubt: the grants of a preset count as grants
// that the caller gives.
func TestAPresetGivesNoGrantsInDoubt(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startDoubtingDaemon(t)
	d.SetAgentPresets(map[string]config.AgentPreset{"wide": {Agent: "claude", Grants: []string{"respond"}}})
	twoWindowSession(t, d, "crew")
	resp := detachedCall(t, sp, "send", requestLine(t, "start-agent", map[string]any{"session": "crew", "preset": "wide", "low_memory": true}))
	if !refusedInDoubt(resp) {
		t.Errorf("a preset gave respond: %v", resp)
	}
}

// TestAProgramStartedFromAPaneMayGiveTheDefaultGrants: a terminal that the
// person started from a pane still starts panes with the default grants or
// fewer, and a caller that is not in doubt gives any grants.
func TestAProgramStartedFromAPaneMayGiveTheDefaultGrants(t *testing.T) {
	skipWithoutPeerPID(t)
	for _, doubt := range []bool{true, false} {
		d, sp := startTestDaemon(t)
		give := []string{"read", "write", "respond", "admin"}
		if doubt {
			startedInAPane(d)
			give = []string{"read"}
		}
		d.manager.grants.setPolicy(config.ResolvedPermissions{Strict: true, Grants: []string{"read", "mail"}})
		twoWindowSession(t, d, "crew")
		res := result(t, detachedCall(t, sp, "send", requestLine(t, "new-window", map[string]any{"session": "crew", "grants": give})))
		id, _ := res["window_id"].(string)
		if g, explicit := d.manager.grants.effective(id); !explicit || g != grantsFromNames(give) {
			t.Errorf("in doubt %v: the pane holds %s, want %v", doubt, g, give)
		}
	}
}

// TestAProgramStartedFromAPaneCannotConfirmAPluginChange: plugin-confirm
// refuses the changes that the plugin methods refuse, so the command stops
// before it does any work.
func TestAProgramStartedFromAPaneCannotConfirmAPluginChange(t *testing.T) {
	skipWithoutPeerPID(t)
	for _, doubt := range []bool{true, false} {
		d, sp := startTestDaemon(t)
		if doubt {
			startedInAPane(d)
		}
		changes := slices.Sorted(maps.Keys(pluginChanges))
		var lines []string
		for _, change := range changes {
			lines = append(lines, requestLine(t, "plugin-confirm", map[string]any{"change": change, "plugin_id": "none"}))
		}
		for i, resp := range detachedCalls(t, sp, "send", strings.Join(lines, "\n")) {
			if got := refusedInDoubt(resp); got != doubt {
				t.Errorf("%s with the scope of a pane %v: %v", changes[i], doubt, resp)
			}
		}
	}
}
