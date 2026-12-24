package tuie2e

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuitest"
)

const trpPersonAllow = `allow = ["list", "mail", "open", "write", "respond", "files", "transcripts"]`

func trpPersonPane(t *testing.T, far string) string {
	t.Helper()
	fixture, err := os.ReadFile(filepath.Join("testdata", "transcript", "cockpit-auth.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	win, _ := trpAgentPane(t, far, fixture)
	return win
}

func trpAgentPane(t *testing.T, far string, fixture []byte) (win, path string) {
	t.Helper()
	win = firstWindowID(t, far, "work")
	path = filepath.Join(atProjects(far), "src-api", "9a1f0c2e.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	hook := exec.Command(tuiosBin, "agent-hook", "claude-code", "--session", "work", "--window", win)
	hook.Dir = workDirIn(t, far)
	hook.Env = trpEnv(far)
	hook.Stdin = bytes.NewReader(hookPayload(path, "9a1f0c2e"))
	if out, err := hook.CombinedOutput(); err != nil {
		t.Fatalf("SessionStart: %v\n%s", err, out)
	}
	mustCLI(t, far, "set-agent-state", "working", "-s", "work", "-w", win, "--harness", "claude-code")
	return win, path
}

// TestTRPHostPersonThread is the owner's report: click a session of a TRP host
// in the sidebar, then press ctrl+b i. Only the far daemon has the
// conversation, so its text on the Thread tab came over the link.
//
// Negative controls in NEGATIVE_CONTROLS.md, "The person on a TRP host".
func TestTRPHostPersonThread(t *testing.T) {
	near, env, mark, srv := trpHostRigServer(t, func(s trpServer) string { return s.pin }, "")
	trpPersonPane(t, srv.base)
	term := startIn(t, near, startOpts{args: []string{"attach", "here"}, cols: 160, rows: 44, env: env})
	waitWindowCount(t, term, 1, "the local session")
	toggleSidebarViaPalette(t, term)
	railShows(t, term, "work")
	mouseClick(t, term, 3, railRowOf(term.Screen(), "work"), tuitest.MouseLeft, 0)
	waitRailCurrent(t, term, "work")
	windowManagementMode(t, term)
	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatal(err)
	}
	const answer = "Running the auth tests."
	err := term.WaitFor(func(s tuitest.Screen) bool {
		return containsAny(s.Text(), answer, "did not accept this client as the person")
	}, uiTimeout)
	saveCockpitFrames(t, term, "trp-host-thread")
	if err != nil || !strings.Contains(term.Screen().Text(), answer) {
		t.Fatalf("the host did not show the transcript: %v\n%s", err, term.Snapshot())
	}
	noSSH(t, mark)
}

func trpFarVerbs(t *testing.T, near string) *fileVerbConn {
	t.Helper()
	c := dialFileVerbs(t, near)
	c.must("open-host-connection", map[string]any{"host": "far"}, nil)
	return c
}

func trpAttachRaw(t *testing.T, near string) (*fileVerbConn, session.AttachedPayload, error) {
	t.Helper()
	c := dialFileVerbs(t, near)
	c.must("open-host-connection", map[string]any{"host": "far", "attach": true}, nil)
	for _, m := range []struct {
		t session.MessageType
		p any
	}{
		{session.MsgHello, &session.HelloPayload{Version: "e2e", Protocol: session.ProtocolVersion, Width: 100, Height: 30}},
		{session.MsgAttach, &session.AttachPayload{SessionName: "work", Width: 100, Height: 30}},
	} {
		msg, err := session.NewMessage(m.t, m.p)
		if err != nil {
			t.Fatal(err)
		}
		if err := session.WriteMessage(c.conn, msg); err != nil {
			t.Fatal(err)
		}
	}
	var got session.AttachedPayload
	_ = c.conn.SetDeadline(time.Now().Add(uiTimeout))
	for {
		m, err := session.ReadMessage(c.br)
		if err != nil {
			t.Fatalf("read the attach reply: %v", err)
		}
		switch m.Type {
		case session.MsgError:
			var e session.ErrorPayload
			_ = m.ParsePayload(&e)
			return c, got, errors.New(e.Message)
		case session.MsgAttached:
			if err := m.ParsePayload(&got); err != nil {
				t.Fatal(err)
			}
			_ = c.conn.SetDeadline(time.Time{})
			go func(br *bufio.Reader) { _, _ = br.WriteTo(discardAll{}) }(c.br)
			return c, got, nil
		}
	}
}

type discardAll struct{}

func (discardAll) Write(p []byte) (int, error) { return len(p), nil }

func trpVerbCode(err error) string {
	if err == nil {
		return "ok"
	}
	var vf *verbFailure
	if errors.As(err, &vf) {
		return vf.Code
	}
	return err.Error()
}

func trpAttention(t *testing.T, c *fileVerbConn, kind string) map[string]any {
	t.Helper()
	var found map[string]any
	waitUntil(t, "the far Inbox never showed an item of kind "+kind, uiTimeout, func() (bool, string) {
		var res struct {
			Items []map[string]any `json:"items"`
		}
		raw := c.mustRaw("list-attention", map[string]any{"session": "held"})
		_ = json.Unmarshal(raw, &res)
		for _, it := range res.Items {
			if it["kind"] == kind && (kind != "approval" || it["request_id"] != nil) {
				found = it
				return true, ""
			}
		}
		return false, string(raw)
	})
	return found
}

func trpPaneRun(t *testing.T, base, sess, line string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	mustCLI(t, base, "send-text", "-s", sess, line+" >"+out+".part 2>&1; mv "+out+".part "+out+"\n")
	var got []byte
	waitUntil(t, "the program in the pane never ended", uiTimeout, func() (bool, string) {
		var err error
		got, err = os.ReadFile(out)
		return err == nil, ""
	})
	return string(got)
}

// TestTRPHostPersonVerbs attaches to a session of a TRP host through the hub,
// as the sidebar does, and uses the nonce of that attach on a second
// connection, as the client does. Every verb of the person must work.
//
// First each caller that is not the person tries the same verbs with the same
// live nonce, and every one must get not_human: a hub with another key, a hub
// whose key line forces stdio-proxy, a program in a pane of the hub and a
// program in a pane of the host. A link with no attach gets not_human too, and
// so does the nonce once its attach has ended. The other callers go first, so
// a verb they got through would leave nothing for the person to answer.
//
// How it could pass wrongly, and what holds each case:
//   - The items could be gone or never there: the person answers the same
//     request ids after the refusals, and the waiting hook and the waiting
//     ask-human must print the answers.
//   - The other hubs could be refused for another reason, such as no link or
//     no capability: each must list the far windows, and the code must be
//     not_human, which the policy never gives.
//
// Negative controls in NEGATIVE_CONTROLS.md, "The person on a TRP host".
func TestTRPHostPersonVerbs(t *testing.T) {
	near, _, mark, srv := trpHostRigServer(t, func(s trpServer) string { return s.pin }, "")
	far := srv.base
	applyRemoteConfig(t, far, "[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 300\n[hosts.\"*\"]\n"+trpPersonAllow+"\n[hosts.pinned]\n"+trpPersonAllow+"\n")
	win := trpPersonPane(t, srv.base)
	mustCLI(t, far, "new", "held", "--detach")
	mustCLI(t, far, "new-window", "-s", "held", "--no-focus", "finished")
	mustCLI(t, far, "set-agent-state", "working", "-s", "held", "-w", "finished", "--harness", "claude-code")
	mustCLI(t, far, "set-agent-state", "done", "-s", "held", "-w", "finished", "--harness", "claude-code", "-m", "tests pass")

	hub := func(options string) string {
		base := t.TempDir()
		killDaemon(t, base)
		trpAuthorize(t, far, options+trpKey(t, base))
		startTRPHub(t, base, srv, srv.pin, "")
		return base
	}
	other := hub("")
	pinned := hub(`command="tuios stdio-proxy --as pinned",restrict `)

	person := trpFarVerbs(t, near)
	callers := map[string]*fileVerbConn{"another key": trpFarVerbs(t, other), "a key that forces stdio-proxy": trpFarVerbs(t, pinned)}

	hook := startHeldHookIn(t, far, "held", `{"hook_event_name":"PermissionRequest","session_id":"e2e-trp-person","tool_name":"Bash","tool_input":{"command":"npm test"}}`)
	approval := trpAttention(t, person, "approval")
	asked := startAskHuman(t, far, "-s", "held", "Ship it?", "-o", "yes", "-o", "no")
	question := trpAttention(t, person, "ask")
	finished := trpAttention(t, person, "finished")

	verbs := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"agent-transcript", map[string]any{"session": "work", "window": win}, "ok"},
		{"respond", map[string]any{"session": "work", "window": win, "action": "approve"}, "prompt_changed"},
		{"reply-approval", map[string]any{"request_id": approval["request_id"], "decision": "once", "summary": approval["summary"]}, "ok"},
		{"answer-ask", map[string]any{"request_id": question["request_id"], "answer": "yes"}, "ok"},
		{"dismiss-attention", map[string]any{"id": finished["id"]}, "ok"},
		{"queue-prompt", map[string]any{"session": "work", "window": win, "text": "run the tests again"}, "ok"},
		{"paste-image", map[string]any{"session": "work", "window": win, "content": base64.StdEncoding.EncodeToString(fakeImage())}, "ok"},
	}
	try := func(c *fileVerbConn, nonce string, i int) (string, string) {
		p := map[string]any{"human_nonce": nonce}
		for k, v := range verbs[i].params {
			p[k] = v
		}
		raw, err := c.call(verbs[i].name, p)
		return trpVerbCode(err), string(raw)
	}
	sendAsHuman := func(c *fileVerbConn, nonce string) bool {
		var res struct {
			Verified bool `json:"verified_human"`
		}
		c.must("send-agent-message", map[string]any{"session": "work", "to": win, "from": "human", "text": "hello", "human_nonce": nonce}, &res)
		return res.Verified
	}
	refusedAll := func(who string, c *fileVerbConn, nonce string) {
		t.Helper()
		c.mustRaw("list-windows", map[string]any{"session": "work"})
		for i, v := range verbs {
			if code, raw := try(c, nonce, i); code != "not_human" {
				t.Errorf("ASSERTION: %s called %s with a nonce that is not its own: want not_human, got %s %s", who, v.name, code, raw)
			}
		}
		if sendAsHuman(c, nonce) {
			t.Errorf("ASSERTION: %s sent mail that is verified as the person's", who)
		}
	}

	refusedAll("a link with no attach", person, atMadeUpNonce)
	at, reply, err := trpAttachRaw(t, near)
	if err != nil || reply.HumanNonce == "" {
		t.Fatalf("ASSERTION: the attach of the person's client got no nonce: %v", err)
	}
	nonce := reply.HumanNonce
	for who, c := range callers {
		refusedAll(who, c, nonce)
	}

	helpers := t.TempDir()
	for _, name := range []string{"humancall", "trpperson"} {
		if out, err := exec.Command("go", "build", "-o", filepath.Join(helpers, name), "./testdata/"+name).CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", name, err, out)
		}
	}
	got := trpPaneRun(t, near, "here", strings.Join([]string{filepath.Join(helpers, "trpperson"), hubSocket(near), "far", "work", win, nonce}, " "))
	if !containsAll(got, "ATTACH_NONCE=false", "PRESENCE=forbidden", "OWN=not_human", "HANDED=not_human", "DONE") {
		t.Errorf("ASSERTION: a program in a pane of the hub acted as the person on the host:\n%s", got)
	}
	got = trpPaneRun(t, far, "held", strings.Join([]string{filepath.Join(helpers, "humancall"), hubSocket(far), "work", win, nonce}, " "))
	if !containsAll(got, "PRESENCE=forbidden", "READ=not_human") {
		t.Errorf("ASSERTION: a program in a pane of the host acted as the person:\n%s", got)
	}
	if t.Failed() {
		return
	}

	for i, v := range verbs {
		if code, raw := try(person, nonce, i); code != v.want {
			t.Errorf("ASSERTION: the person called %s over TRP: want %s, got %s %s", v.name, v.want, code, raw)
		}
	}
	if !sendAsHuman(person, nonce) {
		t.Error("ASSERTION: the person's own mail over TRP is not verified")
	}
	select {
	case err := <-hook.exited:
		if err != nil || !strings.Contains(hook.stdout.String(), `"behavior":"allow"`) {
			t.Errorf("ASSERTION: the held hook did not get the person's allow: %v %s", err, hook.stdout.String())
		}
	case <-time.After(uiTimeout):
		t.Error("ASSERTION: the held hook never got the person's answer")
	}
	select {
	case run := <-asked:
		if run.err != nil || !strings.Contains(run.out, "yes") {
			t.Errorf("ASSERTION: ask-human did not get the person's answer: %v %s", run.err, run.out)
		}
	case <-time.After(uiTimeout):
		t.Error("ASSERTION: ask-human never got the person's answer")
	}

	_ = at.conn.Close()
	waitUntil(t, "ASSERTION: the nonce still works after its attach ended", uiTimeout, func() (bool, string) {
		code, _ := try(person, nonce, 0)
		return code == "not_human", code
	})
	noSSH(t, mark)
}

// TestTRPHostAttachKeepsTheHostPolicy holds the attach of a TRP host link to
// the [hosts] table of the host. The table lets every other machine write and
// this hub, by its name, only list. The attach must be refused, and must work
// once the table of that name allows it.
//
// Negative controls in NEGATIVE_CONTROLS.md, "The person on a TRP host".
func TestTRPHostAttachKeepsTheHostPolicy(t *testing.T) {
	near, _, _, srv := trpHostRigServer(t, func(s trpServer) string { return s.pin }, "")
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	name, _, _ := strings.Cut(strings.ToLower(host), ".")
	policy := func(allow string) {
		applyRemoteConfig(t, srv.base, "[hosts.\"*\"]\n"+trpPersonAllow+"\n[hosts."+name+"]\n"+allow+"\n")
	}
	policy(`allow = ["list"]`)
	if _, _, err := trpAttachRaw(t, near); err == nil || !strings.Contains(err.Error(), "write") {
		t.Fatalf("ASSERTION: a hub that may only list attached to a session of the host: %v", err)
	}
	policy(trpPersonAllow)
	if _, got, err := trpAttachRaw(t, near); err != nil || got.HumanNonce == "" {
		t.Fatalf("ASSERTION: a hub that may write did not attach as the person: %v", err)
	}
}
