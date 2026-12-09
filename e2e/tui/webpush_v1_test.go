package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Web Push payload v1 fields, end to end: a real daemon, the stub push
// service on loopback, and this test as the phone.
//
// TestWebPushCarriesTheAnswerFields: an agent in a pane shows Claude Code's
// permission menu and goes needs_input. The open push carries prompt_id,
// question, choices and actions, and respond takes that prompt_id: the key
// reaches the pane. A held plan's open carries plan_head, the first line of
// the plan. An ask's open carries its question. Each item's close has the
// open's Topic.
//
// TestWebPushContentFree: with [notify.webpush] content_free = true, the open
// and the close carry only v, type, id, content_free and count. No session,
// window, machine, name, summary or command is in the plain text.
//
// The artifacts in TUIOS_E2E_FRAMES are webpush-v1-transcript.json and
// webpush-content-free-transcript.json: every push the stub received,
// decrypted.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - webPusher.note calls no extras: the open has no prompt_id.
//   - the content-free arm cut from enqueueLocked: the open names the session.

func pushTestSetup(t *testing.T, extra string) (base string, stub *stubPush, ctl *linkStream, nonce, w0 string) {
	t.Helper()
	base = t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 60\n\n" +
		"[notify.webpush]\nallow_insecure = true\n" + extra + "\n" +
		"[hosts.phone]\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\"]\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "new", streamSession, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	stub = startStubPush(t)
	ctl = startPhoneLink(t, base).open(t, true)
	pres, verr := ctl.call(t, "attach-presence", nil)
	if verr != nil {
		t.Fatalf("attach-presence: %v", verr)
	}
	nonce = pres["human_nonce"].(string)
	wins, verr := ctl.call(t, "list-windows", map[string]any{"session": streamSession})
	if verr != nil {
		t.Fatalf("list-windows: %v", verr)
	}
	w0 = wins["windows"].([]any)[0].(map[string]any)["window_id"].(string)
	return base, stub, ctl, nonce, w0
}

func registerPushPhone(t *testing.T, ctl *linkStream, stub *stubPush, nonce, device string, k phoneKeys, kinds []string) {
	t.Helper()
	p := map[string]any{"endpoint": stub.url("/s/" + device), "p256dh": k.p256dh(), "auth": k.authB64(), "device": device, "human_nonce": nonce}
	if kinds != nil {
		p["kinds"] = kinds
	}
	if _, verr := ctl.call(t, "register-push", p); verr != nil {
		t.Fatalf("register-push %s: %v", device, verr)
	}
}

func saveTranscript(t *testing.T, name string, k phoneKeys, reqs []stubReq) {
	t.Helper()
	for i := range reqs {
		if reqs[i].Payload == nil {
			if plain, err := k.decrypt(reqs[i].Body); err == nil {
				_ = json.Unmarshal(plain, &reqs[i].Payload)
			}
		}
	}
	if dir := os.Getenv("TUIOS_E2E_FRAMES"); dir != "" {
		data, _ := json.MarshalIndent(reqs, "", "  ")
		_ = os.WriteFile(filepath.Join(dir, name), data, 0o644)
	}
}

func otherPromptID(pid string) string {
	if pid[0] == '0' {
		return "1" + pid[1:]
	}
	return "0" + pid[1:]
}

func startPlanHook(t *testing.T, base, window, plan string) *approvalHook {
	t.Helper()
	in, _ := json.Marshal(map[string]any{
		"hook_event_name": "PermissionRequest", "session_id": "e2e-plan", "tool_name": "ExitPlanMode",
		"tool_input": map[string]any{"plan": plan},
	})
	return startHookWith(t, base, window, string(in))
}

func TestWebPushCarriesTheAnswerFields(t *testing.T) {
	base, stub, ctl, nonce, w0 := pushTestSetup(t, "")
	phone := newPhoneKeys(t)
	registerPushPhone(t, ctl, stub, nonce, "pixel", phone, nil)
	defer func() { saveTranscript(t, "webpush-v1-transcript.json", phone, stub.requests("/s/pixel")) }()

	script := filepath.Join(base, "agent.sh")
	if err := os.WriteFile(script, []byte(peekAgentScript), 0o700); err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(base, "got")
	if out, err := tuiosCLI(t, base, "send-text", "-s", streamSession, "-w", w0, "sh "+script+" "+got+"\n"); err != nil {
		t.Fatalf("start the agent: %v\n%s", err, out)
	}
	waitForCapture(t, base, nil, []string{"-s", streamSession, "-w", w0}, "Do you want to proceed?")
	if out, err := tuiosCLI(t, base, "set-agent-state", "-s", streamSession, "-w", w0, "needs_input",
		"--kind", "approval", "--harness", "claude-code", "-m", "Bash: rm -rf build"); err != nil {
		t.Fatalf("set-agent-state: %v\n%s", err, out)
	}
	open := waitPush(t, stub, phone, "/s/pixel", func(p map[string]any) bool {
		return p["type"] == "open" && p["kind"] == "approval"
	})
	p := open.Payload
	pid, _ := p["prompt_id"].(string)
	if pid == "" {
		t.Fatalf("ASSERTION: the open of a prompt on the pane has no prompt_id: %v", p)
	}
	if q, _ := p["question"].(string); !strings.Contains(q, "proceed") || len(q) > 200 {
		t.Errorf("ASSERTION: question %q, want the prompt line, at most 200 bytes", q)
	}
	choices, _ := p["choices"].([]any)
	if len(choices) != 3 || fmt.Sprint(choices[0]) != "map[label:Yes n:1]" {
		t.Errorf("ASSERTION: choices %v, want the three numbered options", choices)
	}
	acts := fmt.Sprint(p["actions"])
	if !strings.Contains(acts, "approve") || !strings.Contains(acts, "deny") {
		t.Errorf("ASSERTION: actions %s, want approve and deny", acts)
	}
	if _, verr := ctl.call(t, "respond", map[string]any{"session": streamSession, "window": w0, "action": "approve", "prompt_id": otherPromptID(pid), "human_nonce": nonce}); verr == nil {
		t.Fatalf("respond with a changed prompt_id was taken")
	}
	if _, verr := ctl.call(t, "respond", map[string]any{"session": streamSession, "window": w0, "action": "approve", "prompt_id": pid, "human_nonce": nonce}); verr != nil {
		t.Fatalf("ASSERTION: respond refused the prompt_id of the push: %v", verr)
	}
	waitUntil(t, "the pane gets 1 from respond", uiTimeout, func() (bool, string) {
		b, _ := os.ReadFile(got)
		return string(b) == "1", fmt.Sprintf("the pane got %q", b)
	})
	if out, err := tuiosCLI(t, base, "set-agent-state", "-s", streamSession, "-w", w0, "working"); err != nil {
		t.Fatalf("set-agent-state working: %v\n%s", err, out)
	}
	closed := waitPush(t, stub, phone, "/s/pixel", func(c map[string]any) bool { return c["type"] == "close" && c["id"] == p["id"] })
	if closed.Headers["Topic"] != open.Headers["Topic"] {
		t.Errorf("the close's topic %q differs from the open's %q", closed.Headers["Topic"], open.Headers["Topic"])
	}

	hook := startPlanHook(t, base, w0, "## Ship the phone push\n\n1. Add the fields.\n2. Test them.\n")
	planOpen := waitPush(t, stub, phone, "/s/pixel", func(p map[string]any) bool {
		return p["type"] == "open" && p["kind"] == "plan" && p["request_id"] != nil
	})
	if h := planOpen.Payload["plan_head"]; h != "Ship the phone push" {
		t.Errorf("ASSERTION: plan_head %v, want the first line of the plan", h)
	}
	if _, has := planOpen.Payload["prompt_id"]; has {
		t.Errorf("a held plan's open has a prompt_id: %v", planOpen.Payload)
	}
	if _, verr := ctl.call(t, "reply-approval", map[string]any{"request_id": planOpen.Payload["request_id"], "decision": "deny", "human_nonce": nonce}); verr != nil {
		t.Fatalf("reply-approval: %v", verr)
	}
	hook.wait(t)

	question := "Which branch gets the release notes?"
	_ = startAskHuman(t, base, "-s", streamSession, "--timeout", "60000", question, "-o", "main", "-o", "next")
	asked := waitPush(t, stub, phone, "/s/pixel", func(p map[string]any) bool { return p["type"] == "open" && p["kind"] == "ask" })
	if asked.Payload["question"] != question {
		t.Errorf("ASSERTION: the ask's question is %v, want %q", asked.Payload["question"], question)
	}
}

func TestWebPushContentFree(t *testing.T) {
	base, stub, ctl, nonce, w0 := pushTestSetup(t, "content_free = true\n")
	phone := newPhoneKeys(t)
	registerPushPhone(t, ctl, stub, nonce, "pixel", phone, nil)
	defer func() { saveTranscript(t, "webpush-content-free-transcript.json", phone, stub.requests("/s/pixel")) }()

	hook := startApprovalHook(t, base, w0)
	open := waitPush(t, stub, phone, "/s/pixel", func(p map[string]any) bool { return p["type"] == "open" })
	plain, err := phone.decrypt(open.Body)
	if err != nil {
		t.Fatal(err)
	}
	keys := func(p map[string]any) []string {
		var ks []string
		for k := range p {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		return ks
	}
	if got := fmt.Sprint(keys(open.Payload)); got != "[content_free count id type v]" {
		t.Fatalf("ASSERTION: a content-free open has the fields %s, want only content_free count id type v: %s", got, plain)
	}
	if open.Payload["count"] != float64(1) || open.Payload["content_free"] != true {
		t.Errorf("ASSERTION: content-free open %s, want count 1", plain)
	}
	for _, secret := range []string{streamSession, "npm test", "Bash", w0[:8]} {
		if strings.Contains(string(plain), secret) {
			t.Errorf("ASSERTION: the content-free push has %q in it: %s", secret, plain)
		}
	}
	if open.Headers["Urgency"] != "high" || open.Headers["Ttl"] != "3600" {
		t.Errorf("content-free open headers %v", open.Headers)
	}
	var reqID string
	waitUntil(t, "a held approval under the pushed id", uiTimeout, func() (bool, string) {
		items, verr := ctl.call(t, "list-attention", nil)
		if verr != nil {
			return false, verr.String()
		}
		for _, it := range items["items"].([]any) {
			m := it.(map[string]any)
			if m["id"] == open.Payload["id"] {
				reqID, _ = m["request_id"].(string)
			}
		}
		return reqID != "", fmt.Sprintf("no held approval under the pushed id %v: %v", open.Payload["id"], items["items"])
	})
	if _, verr := ctl.call(t, "reply-approval", map[string]any{"request_id": reqID, "decision": "deny", "human_nonce": nonce}); verr != nil {
		t.Fatalf("reply-approval: %v", verr)
	}
	hook.wait(t)
	closed := waitPush(t, stub, phone, "/s/pixel", func(p map[string]any) bool { return p["type"] == "close" })
	if got := fmt.Sprint(keys(closed.Payload)); got != "[content_free id type v]" {
		t.Errorf("ASSERTION: a content-free close has the fields %s, want content_free id type v (count 0 left out)", got)
	}
	if closed.Payload["id"] != open.Payload["id"] || closed.Headers["Topic"] != open.Headers["Topic"] {
		t.Errorf("the close %v does not match the open %v", closed.Payload, open.Payload)
	}
}
