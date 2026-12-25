package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const accessNoticeKey = "ctrl+b j"

func attachHome(t *testing.T, base string, cols, rows int) *tuitest.Terminal {
	t.Helper()
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-home"}, cols: cols, rows: rows})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	pause(t, "no sign on screen says a client that just booted is ready for keys", insertGuard)
	return term
}

func openAccess(t *testing.T, term *tuitest.Terminal, title string) {
	t.Helper()
	sendKeys(t, term, tuitest.Ctrl('b'), "j")
	waitText(t, term, "the access dialog", title)
	pause(t, "the dialog takes no key in its first half second", 700*time.Millisecond)
}

func (f *childBoundsFixture) fromPane(pane, name, line string) string {
	f.t.Helper()
	out := filepath.Join(f.base, name+".out")
	f.typeIn(pane, line+" > "+out+" 2>&1; echo RC=$? >> "+out)
	return waitForFileText(f.t, out, func(s string) bool { return strings.Contains(s, "RC=") }, name+" never finished")
}

func (f *childBoundsFixture) leadProgram() {
	f.t.Helper()
	script := filepath.Join(f.base, "lead.sh")
	if err := os.WriteFile(script, []byte("echo LEAD-READY\nwhile read -r line; do eval \"$line\"; done\n"), 0o755); err != nil {
		f.t.Fatal(err)
	}
	f.typeIn(f.lead, "sh "+script)
	waitUntil(f.t, "the lead's program runs", 20*time.Second, func() (bool, string) {
		screen, _ := tuiosCLI(f.t, f.base, "capture-pane", "-s", f.sess, "-w", f.lead)
		return strings.Contains(screen, "LEAD-READY"), screen
	})
}

func (f *childBoundsFixture) leadWho() string { return "claude-code in pane " + f.lead[:8] }

func accessListed(t *testing.T, base string) string {
	t.Helper()
	return mustCLI(t, base, "access")
}

// TestALeadIsOfferedItsAgentsStartupQuestions: two agents of a lead wait on
// the folder trust question. Nobody typed a command: the dock says that the
// lead may answer them, the dialog opens on one key, and "Always for this
// lead" lets the lead's own answer reach its worker. Removing it in the access
// list takes it away again.
//
// NEGATIVE CONTROL: with offerLeadAccess not called from childWaitRouted,
// no message shows.
func TestALeadIsOfferedItsAgentsStartupQuestions(t *testing.T) {
	f := newChildBoundsFixture(t, "", map[string]string{"trust.sh": childTrustReadsAnswer})
	f.leadProgram()
	mustCLI(t, f.base, "new", "e2e-home", "--detach")
	term := attachHome(t, f.base, 160, 45)
	f.child("worker", "trust.sh", f.lead)
	f.waitNeedsInput("worker")
	waitText(t, term, "the message on the dock", f.leadWho(), accessNoticeKey)
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "notice")

	openAccess(t, term, "Let this agent answer startup questions?")
	waitText(t, term, "the first worker's wait", "This agent started another agent.", "“worker”", "Only this one")
	f.child("second", "trust.sh", f.lead)
	f.waitNeedsInput("second")
	waitText(t, term, "both waits", "Both wait on a startup question", "“second”", "Only these 2")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "dialog")
	pause(t, "the dialog changed, so it takes no key for half a second", 700*time.Millisecond)
	sendKeys(t, term, keyDown, keyDown, keyEnter)
	waitUntil(t, "the dialog closes", uiTimeout, func() (bool, string) {
		return !strings.Contains(term.Screen().Text(), "Let this agent answer"), term.Snapshot()
	})

	var peek struct {
		PromptID string `json:"prompt_id"`
	}
	raw := mustCLI(t, f.base, "peek-prompt", "-s", f.sess, "-w", "worker", "--json")
	if err := json.Unmarshal([]byte(raw), &peek); err != nil || peek.PromptID == "" {
		t.Fatalf("peek-prompt gave no prompt_id: %v\n%s", err, raw)
	}
	if got := f.fromPane(f.lead, "answer", "tuios respond -s "+f.sess+" -w worker --prompt-id "+peek.PromptID+" approve"); !strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the lead's answer failed after the person allowed it:\n%s", got)
	}
	waitUntil(t, "the worker reads the lead's answer", 20*time.Second, func() (bool, string) {
		screen, _ := tuiosCLI(t, f.base, "capture-pane", "-s", f.sess, "-w", "worker")
		return strings.Contains(screen, "GOT-1"), screen
	})

	list := accessListed(t, f.base)
	id := regexp.MustCompile(`\[(\S+)\]`).FindStringSubmatch(list)
	if !strings.Contains(list, f.leadWho()+": answer startup questions") || id == nil {
		t.Fatalf("ASSERTION: the access list does not name the lead:\n%s", list)
	}
	mustCLI(t, f.base, "access", "remove", id[1])
	raw = mustCLI(t, f.base, "peek-prompt", "-s", f.sess, "-w", "second", "--json")
	if err := json.Unmarshal([]byte(raw), &peek); err != nil {
		t.Fatal(err)
	}
	if got := f.fromPane(f.lead, "after", "tuios respond -s "+f.sess+" -w second --prompt-id "+peek.PromptID+" approve"); strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the lead still answers after the person removed the access:\n%s", got)
	}
}

// TestAnAgentAsksForAccessItWasRefused: a pane that holds no grant to type in
// others is refused, the refusal names request-access, and the person's "For
// this task" lets the same command through.
//
// NEGATIVE CONTROL: with setExtraLocked cut from answerAccess, the second
// send-text is refused as the first.
func TestAnAgentAsksForAccessItWasRefused(t *testing.T) {
	f := newChildBoundsFixture(t, "", nil)
	mustCLI(t, f.base, "new", "e2e-home", "--detach")
	other := f.agentShell("web", "")
	mustCLI(t, f.base, "set-pane-grants", "-s", f.sess, "-w", other, "--grants", "read")
	mustCLI(t, f.base, "set-pane-grants", "-s", f.sess, "-w", f.lead, "--grants", "read")
	term := attachHome(t, f.base, 160, 45)

	send := "tuios send-text -s " + f.sess + " -w " + other + " 'echo RESTARTED\n'"
	if got := f.fromPane(f.lead, "before", send); strings.Contains(got, "RC=0") || !strings.Contains(got, "tuios request-access write --reason") {
		t.Fatalf("ASSERTION: the refusal does not name request-access:\n%s", got)
	}
	out := filepath.Join(f.base, "ask.out")
	f.typeIn(f.lead, "tuios request-access write --reason 'Restart the dev server in pane web' > "+out+" 2>&1; echo RC=$? >> "+out)
	waitText(t, term, "the message on the dock", f.leadWho())
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "notice")
	openAccess(t, term, "Let this agent type in other panes?")
	waitText(t, term, "the agent's words, marked", "“lead”", "The agent says", "“Restart the dev server in pane web”")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "dialog")
	sendKeys(t, term, keyDown, keyEnter)
	if got := waitForFileText(t, out, func(s string) bool { return strings.Contains(s, "RC=") }, "request-access never finished"); !strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: request-access did not report the Yes:\n%s", got)
	}
	if got := f.fromPane(f.lead, "after", send); !strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: the pane is still refused:\n%s", got)
	}
	if list := accessListed(t, f.base); !strings.Contains(list, "until the agent ends") {
		t.Fatalf("ASSERTION: the access list does not say how long it holds:\n%s", list)
	}
}

// TestAMachineAsksForAccess: the person, attached here to a session on alpha,
// answers an approval there, and alpha does not let this machine yet. The
// client keeps the answer, and the question of alpha opens in the same place,
// over ssh. Esc changes nothing. Yes adds respond to alpha's config.toml
// beside what was there, and the answer that was kept goes by itself. Alpha's
// Inbox then has one line, with no notice that the config waits, and Undo on
// it takes the access back.
//
// NEGATIVE CONTROL: with keepAnswer always false, the first key sends the
// answer and alpha refuses it. With SameHost comparing the transports as
// written, the line stands under a notice that the config waits.
func TestAMachineAsksForAccess(t *testing.T) {
	f := startGlobalFleetWith(t, map[string]string{"beta": "someone@betabox"},
		"# my own note\n[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 120\n")
	for _, args := range [][]string{
		{"new", "agents", "--detach"},
		{"set-window", "-s", "agents", "-w", "0", "--name", "ship"},
		{"set-agent-state", "working", "-s", "agents", "-w", "ship", "--harness", "claude-code"},
	} {
		if out, err := cliWithin(t, f.alpha, f.env, args...); err != nil {
			t.Fatalf("%v on alpha: %v\n%s", args, err, out)
		}
	}
	hook := startHeldHookIn(t, f.alpha, "agents", `{"hook_event_name":"PermissionRequest","session_id":"e2e-access","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`)
	term := attachAgentsViewOnAlpha(t, f)
	waitText(t, term, "alpha's held approval, and what its first answer does", "Allow Bash?", "$ go test", "The first time, alpha asks you if this machine may answer.")
	_ = term.WaitStable(uiTimeout)
	path := filepath.Join(f.alpha, "XDG_CONFIG_HOME", "tuios", "config.toml")
	ask := func() {
		t.Helper()
		pause(t, "the view takes no answer key in the moment after a card is shown", answerSettle)
		sendKeys(t, term, "a")
		waitText(t, term, "the answer that waits", "Your answer: Allow once", "See the question")
		savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "kept")
		sendKeys(t, term, tuitest.Enter)
		waitText(t, term, "the question of alpha", "This question is from alpha.", "answer agents on alpha?", "Say Yes only if you just pressed an answer")
		savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "question")
		pause(t, "the question takes no Yes in its first moment", time.Second)
	}
	ask()
	sendKeys(t, term, tuitest.Esc)
	waitText(t, term, "the answer that still waits", "Your answer waits: Allow once.")
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "\"respond\"") {
		t.Fatalf("ASSERTION: esc on the question changed alpha's config.toml (%v):\n%s", err, data)
	}
	ask()
	sendKeys(t, term, "y")
	config := waitForFileText(t, path, func(s string) bool { return strings.Contains(s, "\"respond\"") }, "alpha's config.toml never named respond")
	for _, keep := range []string{"# my own note", "hold_seconds = 120", "\"mail\""} {
		if !strings.Contains(config, keep) {
			t.Errorf("ASSERTION: the edit lost %s:\n%s", keep, config)
		}
	}
	select {
	case <-hook.exited:
	case <-time.After(20 * time.Second):
		t.Fatalf("ASSERTION: after the Yes, the approval is still held:\n%s", term.Snapshot())
	}

	there := startIn(t, f.alpha, startOpts{args: []string{"attach", "agents"}, cols: 160, rows: 45, env: f.env})
	if err := there.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("no client on alpha: %v\n%s", err, there.Snapshot())
	}
	windowManagementMode(t, there)
	sendKeys(t, there, tuitest.Ctrl('b'), "i")
	waitText(t, there, "the line that says who may answer", "Access you gave", "may answer agents here")
	stayTrue(t, "no notice that the config waits", 5*time.Second, func() (bool, string) {
		has, out := alphaInboxHas(t, f, "config apply")
		return !has, out
	})
	sendKeys(t, there, keyUp, keyUp, keyUp)
	waitText(t, there, "the button that takes it back", "may answer agents here since", "1  Undo")
	savePNG(t, there.Screen(), hostPalette(t, ""), artifactDir(t), "line")
	sendKeys(t, there, "1")
	waitForFileText(t, path, func(s string) bool { return !strings.Contains(s, "\"respond\"") && strings.Contains(s, "\"mail\"") }, "Undo never took respond away")
	waitUntil(t, "the line goes with the access", uiTimeout, func() (bool, string) {
		has, out := alphaInboxHas(t, f, "may answer agents here since")
		return !has, out
	})
}

// TestNothingButTheDialogAnswersARequest: a request waits. The pane that made
// it, send-keys and a tape through the client, and gui-bridge, which adds a
// person's nonce to what a remote client sends, each try to open the dialog or to
// answer Yes. The request stays open and the pane gets nothing. Keys pressed
// within half a second of the dialog do nothing either, and Enter on its first
// row then refuses.
//
// NEGATIVE CONTROL: with Access left out of askIsUpgrade, gui-bridge answers.
func TestNothingButTheDialogAnswersARequest(t *testing.T) {
	f := newChildBoundsFixture(t, "", nil)
	mustCLI(t, f.base, "new", "e2e-home", "--detach")
	mustCLI(t, f.base, "set-pane-grants", "-s", f.sess, "-w", f.lead, "--grants", "read,write")
	term := attachHome(t, f.base, 160, 45)
	bridge := startBridgeWith(t, f.base, bridgeOpts{args: []string{"--session", "e2e-home"}, cols: 120, rows: 40, keepDaemon: true, name: "e2e-home"})
	if got := f.fromPane(f.lead, "ask", "tuios request-access files --reason 'Copy the build here' --no-wait"); !strings.Contains(got, "RC=2") {
		t.Fatalf("request-access --no-wait gave:\n%s", got)
	}
	waitText(t, term, "the message on the dock", f.leadWho())
	request := ""
	items, _ := mustCall(t, f.base, "list-attention", map[string]any{})["items"].([]any)
	for _, raw := range items {
		if it, ok := raw.(map[string]any); ok && it["access"] != nil {
			request, _ = it["request_id"].(string)
		}
	}
	if request == "" {
		t.Fatalf("list-attention shows no request for access: %v", items)
	}
	const yes = "Always for this pane"
	still := func(what string) {
		t.Helper()
		if list := accessListed(t, f.base); !strings.Contains(list, f.leadWho()+": copy files\n  open") {
			t.Fatalf("ASSERTION: %s answered the request:\n%s", what, list)
		}
		if strings.Contains(term.Screen().Text(), "Let this agent copy files?") {
			t.Fatalf("ASSERTION: %s opened the dialog:\n%s", what, term.Snapshot())
		}
	}

	for name, params := range map[string]string{
		"plain":  `{"request_id":"` + request + `","answer":"` + yes + `"}`,
		"marked": `{"request_id":"` + request + `","answer":"` + yes + `","upgrade_dialog":true,"human_nonce":"0123456789abcdef0123456789abcdef"}`,
	} {
		if got := f.fromPane(f.lead, "pane-"+name, "tuios call answer-ask '"+params+"'"); strings.Contains(got, "RC=0") {
			t.Fatalf("ASSERTION: the pane answered its own request (%s):\n%s", name, got)
		}
		still("the pane")
	}
	if got := f.fromPane(f.lead, "list", "tuios access"); strings.Contains(got, "RC=0") {
		t.Fatalf("ASSERTION: a pane read the access list:\n%s", got)
	}

	_, _ = tuiosCLI(t, f.base, "send-keys", "-s", "e2e-home", "ctrl+b j Down Enter")
	still("send-keys")
	tape := filepath.Join(t.TempDir(), "yes.tape")
	if err := os.WriteFile(tape, []byte("Press ctrl+b j Down Enter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = tuiosCLI(t, f.base, "tape", "exec", "-s", "e2e-home", tape)
	still("a tape")

	for name, params := range map[string]map[string]any{
		"plain":  {"request_id": request, "answer": yes},
		"marked": {"request_id": request, "answer": yes, "upgrade_dialog": true},
	} {
		if res := bridge.verb("answer-ask", params); res.OK {
			t.Fatalf("ASSERTION: gui-bridge answered the request (%s): %+v", name, res)
		}
		still("gui-bridge")
	}

	waitUntil(t, "the bell that the typed keys rang leaves the dock", uiTimeout, func() (bool, string) {
		screen := term.Screen().Text()
		return strings.Contains(screen, f.leadWho()) && !strings.Contains(screen, "+1"), term.Snapshot()
	})
	const title = "Let this agent copy files?"
	sendKeys(t, term, tuitest.Ctrl('b'), "j", keyDown, keyDown, keyEnter)
	waitText(t, term, "the dialog", title)
	pause(t, "keys of the first half second would have answered by now", 1200*time.Millisecond)
	if !strings.Contains(term.Screen().Text(), title) || !strings.Contains(accessListed(t, f.base), "\n  open") {
		t.Fatalf("ASSERTION: keys pressed as the dialog opened answered it:\n%s", term.Snapshot())
	}
	sendKeys(t, term, keyEnter)
	waitUntil(t, "Enter on the first row refuses", uiTimeout, func() (bool, string) {
		list := accessListed(t, f.base)
		return strings.Contains(list, f.leadWho()+": copy files\n  refused"), list
	})
	if got := f.fromPane(f.lead, "again", "tuios request-access files --reason 'Please'"); !strings.Contains(got, "RC=1") {
		t.Fatalf("ASSERTION: a refused pane asked again:\n%s", got)
	}
}
