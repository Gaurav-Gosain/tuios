package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

const trpFarApprovals = "[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 300\n[hosts.\"*\"]\n"

type trpThreadRig struct {
	near, far, win, path string
	env                  []string
	link                 *udpLink
	serverPID            int
}

func newTRPThreadRig(t *testing.T, oneWay time.Duration, allow string) trpThreadRig {
	t.Helper()
	requireReal(t, "a near daemon linked to a far daemon over TRP")
	r := trpThreadRig{near: t.TempDir(), far: remoteMachine(t)}
	useShippedLooks(r.near)
	killDaemon(t, r.near)
	trpAuthorize(t, r.far, trpKey(t, r.near))
	mustCLI(t, r.far, "new", "work", "--detach")
	applyRemoteConfig(t, r.far, trpFarApprovals+allow+"\n")
	r.win, r.path = trpAgentPane(t, r.far, cardsTranscript(t, time.Now(), false))
	mustCLI(t, r.far, "set-window", "-s", "work", "-w", r.win, "--name", "header-fix")
	srv := startTRPServer(t, r.far)
	r.link = startUDPLink(t, srv.port, oneWay, 0)
	pin := srv.pin
	r.serverPID = srv.pid
	srv.port = r.link.port()
	r.env, _ = startTRPHub(t, r.near, srv, pin, "")
	waitUntil(t, "the near daemon never linked far", 60*time.Second, func() (bool, string) {
		h, out := farHost(t, r.near, r.env)
		return h.Status == "up", out
	})
	return r
}

func (r trpThreadRig) client(t *testing.T, cols, rows int) *tuitest.Terminal {
	t.Helper()
	term, _ := r.clientOut(t, cols, rows)
	return term
}

func (r trpThreadRig) clientOut(t *testing.T, cols, rows int) (*tuitest.Terminal, *lockedBuffer) {
	t.Helper()
	host := &lockedBuffer{}
	term := startIn(t, r.near, startOpts{args: []string{"attach", "here"}, cols: cols, rows: rows, shippedLooks: true, out: host,
		env: append([]string{"TERM=xterm-256color", "COLORTERM=truecolor"}, r.env...)})
	waitWindowCount(t, term, 1, "the local session")
	windowManagementMode(t, term)
	return term, host
}

func (r trpThreadRig) farClients(t *testing.T) map[string]bool {
	t.Helper()
	var rows []struct {
		ID  string `json:"client_id"`
		PID int    `json:"pid"`
	}
	out := mustCLI(t, r.far, "list-clients", "--json")
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("list-clients: %v\n%s", err, out)
	}
	ids := make(map[string]bool)
	for _, c := range rows {
		if c.PID == r.serverPID {
			ids[c.ID] = true
		}
	}
	return ids
}

func newClients(before, now map[string]bool) []string {
	var ids []string
	for id := range now {
		if !before[id] {
			ids = append(ids, id)
		}
	}
	return ids
}

func openAgents(t *testing.T, term *tuitest.Terminal) time.Time {
	t.Helper()
	at := time.Now()
	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatal(err)
	}
	return at
}

// TestTRPRemoteThreadWithNoAttach opens the agents view in a session of this
// machine and works with an agent of another machine from there. Nothing
// attaches to the far session.
//
//   - The conversation and its picture show. A fresh line arrives on each open.
//   - A reply waits in the queue of the far machine.
//   - A call the far hook holds is answered with a and Enter.
//   - v shows the far change.
//   - The far session stays detached and keeps its size. After each close,
//     only the original hub connections and its heartbeat may remain.
//
// The log says how long the first thread takes at 25 ms round trip.
//
// Negative controls in NEGATIVE_CONTROLS.md, "The thread of an agent on
// another machine".
func TestTRPRemoteThreadWithNoAttach(t *testing.T) {
	repo := testutil.GitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "README"), []byte("hello\nfarPadding is two rows\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ping := filepath.Join(t.TempDir(), "heartbeat")
	setKnobs(t, "link_ping_client="+ping)
	r := newTRPThreadRig(t, 12500*time.Microsecond, trpPersonAllow)
	mustCLI(t, r.far, "send-text", "-s", "work", "cd "+repo+"\n")
	runStandInAgent(t, func(args ...string) (string, error) { return tuiosCLI(t, r.far, args...) }, "work", "header-fix")
	size := r.farSize(t, "before opening")
	checkSession := func(when string) {
		t.Helper()
		if got := r.farSize(t, when); got != size {
			t.Fatalf("the thread changed the far session %s: got %+v, want %+v", when, got, size)
		}
	}

	r.env = append(r.env, "TUIOS_KITTY_GRAPHICS=1")
	term, host := r.clientOut(t, 200, 80)
	hub := r.farClients(t)
	t.Logf("Original hub connections %v", hub)
	start := openAgents(t, term)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "Now fix the padding.") }, uiTimeout); err != nil {
		saveCockpitFrames(t, term, "remote-thread-missing")
		t.Fatalf("ASSERTION: the thread of the far agent did not show with no attach: %v\n%s", err, term.Snapshot())
	}
	t.Logf("FIRST THREAD at 25 ms round trip: %s after ctrl+b i", time.Since(start).Round(time.Millisecond))
	waitText(t, term, "the image card of the far prompt", "PNG image  320×180")
	waitUntil(t, "the picture of the far prompt is not drawn on its card", uiTimeout, func() (bool, string) {
		return len(hostPictures(t, []byte(host.String()))) > 0, term.Snapshot()
	})
	saveCockpitFrames(t, term, "remote-thread-200", hostPictures(t, []byte(host.String()))...)
	heartbeat := strings.TrimSpace(waitFileHas(t, ping, "the hub did not ping the far daemon", uiTimeout, func(s string) bool {
		return strings.HasSuffix(s, "\n")
	}))
	hub[heartbeat] = true
	checkOpen := func() {
		t.Helper()
		now := r.farClients(t)
		if !now[heartbeat] {
			t.Fatalf("the far daemon does not list the heartbeat %s among %v", heartbeat, now)
		}
		opened := newClients(hub, now)
		t.Logf("Hub heartbeat %s, view connections %v", heartbeat, opened)
		if len(opened) == 0 {
			t.Fatal("the far daemon lists no new connection with the thread open, so this test cannot see one close")
		}
		checkSession("with the thread open")
	}
	checkOpen()

	freshLine := func(id, text string) {
		t.Helper()
		appendTranscript(t, r.path, map[string]any{"type": "assistant", "uuid": id, "isSidechain": false, "timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}})
		waitText(t, term, "a line the far agent wrote later", text)
		t.Logf("The thread shows %q", text)
	}
	const first = "The far tests pass now."
	freshLine("live1", first)

	sendReply(t, term, "Check the far build.")
	waitText(t, term, "the reply in the thread", "Waits until the agent stops work")
	if ls := mustCLI(t, r.far, "queue", "ls", "-s", "work"); !strings.Contains(ls, "Check the far build.") {
		t.Fatalf("ASSERTION: the reply is not in the far queue:\n%s", ls)
	}

	hook := startHeldHookIn(t, r.far, "work", `{"hook_event_name":"PermissionRequest","session_id":"9a1f0c2e","tool_name":"Bash","tool_input":{"command":"npm test"}}`)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return screenHas(s, "Allow Bash?", "$ npm test") }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the call the far agent waits on never showed: %v\n%s", err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "remote-approval-200")
	pause(t, "the view takes no answer key in the moment after a card is shown", answerSettle)
	sendKeys(t, term, "a", tuitest.Enter)
	waitHookAllow(t, term, hook, "the approval of the far agent")

	sendKeys(t, term, "v")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return containsAll(s.Text(), "README", "farPadding") }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the review never showed the far change: %v\n%s", err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "remote-review-200")
	sendKeys(t, term, tuitest.Esc)
	waitText(t, term, "the thread after the review", first)

	closeThread := func(line string) {
		t.Helper()
		checkSession("before closing")
		sendKeys(t, term, tuitest.Esc)
		waitGone(t, term, "the agents view", line)
		checkSession("after closing")
		waitUntil(t, "the connections to the far machine stay open after the view closed", 60*time.Second, func() (bool, string) {
			now := r.farClients(t)
			if left := newClients(hub, now); len(left) != 0 {
				return false, "still connected: " + strings.Join(left, ", ")
			}
			t.Logf("Remaining hub connections %v", now)
			return true, ""
		})
		checkSession("after the view connections closed")
	}
	closeThread(first)

	openAgents(t, term)
	waitText(t, term, "the reopened thread", first)
	const second = "The second build passed too."
	freshLine("live2", second)
	checkOpen()
	closeThread(second)
}

type farThreadSize struct {
	Policy        string `json:"window_size"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	SessionWidth  int    `json:"session_width"`
	SessionHeight int    `json:"session_height"`
}

func (r trpThreadRig) farSize(t *testing.T, when string) farThreadSize {
	t.Helper()
	out := mustCLI(t, r.far, "session-info", "-s", "work", "--json")
	var info struct {
		farThreadSize
		Attached *bool `json:"tui_attached"`
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("session-info: %v\n%s", err, out)
	}
	if info.Attached == nil || *info.Attached {
		t.Fatalf("the far session must report tui_attached=false %s: %s", when, out)
	}
	if info.SessionWidth <= 0 || info.SessionHeight <= 0 {
		t.Fatalf("the far session has no valid session_width or session_height %s: %s", when, out)
	}
	t.Logf("Far session %s: tui_attached=false %+v", when, info.farThreadSize)
	return info.farThreadSize
}

// TestTRPRemoteThreadSlowThenOffline shows the agent of a host 800 ms away,
// at 80 and at 200 columns. The view must name the host at once and then show
// the conversation. Then the network to the host stops, and a client opened
// after that must say so. It must not stay on "Connecting". When the network is
// back, the thread must show in the view that is still open.
//
// Negative controls in NEGATIVE_CONTROLS.md, "The thread of an agent on
// another machine".
func TestTRPRemoteThreadSlowThenOffline(t *testing.T) {
	r := newTRPThreadRig(t, 400*time.Millisecond, trpPersonAllow)
	for _, sz := range []struct {
		name       string
		cols, rows int
	}{{"80", 80, 30}, {"200", 200, 50}} {
		term := r.client(t, sz.cols, sz.rows)
		waitUntil(t, "the far agent is known here", uiTimeout, func() (bool, string) {
			out, _ := tuiosCLI(t, r.near, "list-agents", "--all-hosts")
			return strings.Contains(out, "header-fix"), out
		})
		start := openAgents(t, term)
		if err := term.WaitForText("Connecting to far...", uiTimeout); err != nil {
			t.Fatalf("ASSERTION: the view did not say it connects to the host: %v\n%s", err, term.Snapshot())
		}
		t.Logf("%s columns: Connecting shows %s after ctrl+b i", sz.name, time.Since(start).Round(time.Millisecond))
		saveCockpitFrames(t, term, "remote-connecting-"+sz.name)
		if err := term.WaitForText("Now fix the padding.", 2*uiTimeout); err != nil {
			t.Fatalf("ASSERTION: the thread of a slow host never showed: %v\n%s", err, term.Snapshot())
		}
		t.Logf("%s columns: the thread shows %s after ctrl+b i, 800 ms round trip", sz.name, time.Since(start).Round(time.Millisecond))
		_ = term.WaitStable(uiTimeout)
		saveCockpitFrames(t, term, "remote-slow-"+sz.name)
		_ = term.Close()
	}

	r.link.cut.Store(true)
	for _, sz := range []struct {
		name       string
		cols, rows int
	}{{"80", 80, 30}, {"200", 200, 50}} {
		term := r.client(t, sz.cols, sz.rows)
		openAgents(t, term)
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			text := s.Text()
			return strings.Contains(text, "header-fix") && !containsAny(text, "Connecting to far...", "Reading...")
		}, 3*uiTimeout); err != nil {
			saveCockpitFrames(t, term, "remote-offline-stuck-"+sz.name)
			t.Fatalf("ASSERTION: the view of an offline host never settled: %v\n%s", err, term.Snapshot())
		}
		_ = term.WaitStable(uiTimeout)
		saveCockpitFrames(t, term, "remote-offline-"+sz.name)
		if !containsAny(oneLine(term.Screen()), "far is not connected", "The link to far closed") {
			t.Errorf("ASSERTION: the view does not say that the host is offline:\n%s", term.Snapshot())
		}
		if sz.name == "80" {
			_ = term.Close()
			continue
		}
		r.link.cut.Store(false)
		waitUntil(t, "the thread did not show when the link came back, with the view still open", 90*time.Second, func() (bool, string) {
			return strings.Contains(term.Screen().Text(), "Now fix the padding."), term.Snapshot()
		})
	}
}

func oneLine(s tuitest.Screen) string { return strings.Join(strings.Fields(s.Text()), " ") }

// TestTRPRemoteThreadRefusals holds the rights. A link that may only list and
// mail gets no conversation, and the view names the capability and the table
// to change. A client that send-keys drove gets none either, and no
// connection to the far daemon starts for it.
//
// How it could pass wrongly: the thread could be missing for another reason.
// The same rig shows it as soon as the table allows it, and ctrl+] then opens
// the pane there.
//
// Negative controls in NEGATIVE_CONTROLS.md, "The thread of an agent on
// another machine".
func TestTRPRemoteThreadRefusals(t *testing.T) {
	r := newTRPThreadRig(t, 0, `allow = ["list", "mail"]`)
	const secret = "Now fix the padding."
	for _, sz := range []struct {
		name       string
		cols, rows int
	}{{"80", 80, 30}, {"200", 200, 50}} {
		term := r.client(t, sz.cols, sz.rows)
		openAgents(t, term)
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			return containsAll(s.Text(), `"transcripts"`) && containsAny(oneLine(s), `allow in [hosts`)
		}, uiTimeout); err != nil {
			saveCockpitFrames(t, term, "remote-refused-missing-"+sz.name)
			t.Fatalf("ASSERTION: the view does not name the setting to change: %v\n%s", err, term.Snapshot())
		}
		saveCockpitFrames(t, term, "remote-refused-"+sz.name)
		if strings.Contains(term.Screen().Text(), secret) {
			t.Fatalf("ASSERTION: a link with no transcripts capability showed the conversation:\n%s", term.Snapshot())
		}
		_ = term.Close()
	}

	applyRemoteConfig(t, r.far, trpFarApprovals+`allow = ["list", "mail", "open", "write", "files", "transcripts"]`+"\n")
	hook := startHeldHookIn(t, r.far, "work", `{"hook_event_name":"PermissionRequest","session_id":"9a1f0c2e","tool_name":"Bash","tool_input":{"command":"npm test"}}`)
	term := r.client(t, 200, 50)
	openAgents(t, term)
	waitText(t, term, "the call the far agent waits on", "npm test", secret)
	pause(t, "the view takes no answer key in the moment after a card is shown", answerSettle)
	sendKeys(t, term, "a", tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return containsAll(oneLine(s), "Your answer waits: Allow once.", "It goes when you say Yes on far.")
	}, uiTimeout); err != nil {
		saveCockpitFrames(t, term, "remote-respond-missing")
		t.Fatalf("ASSERTION: the refused answer does not say what to do: %v\n%s", err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "remote-respond-refused-200")
	select {
	case <-hook.exited:
		t.Fatalf("ASSERTION: a link with no respond capability answered the held call: %s", hook.stdout.String())
	default:
	}
	_ = term.Close()

	applyRemoteConfig(t, r.far, trpFarApprovals+trpPersonAllow+"\n")
	term = r.client(t, 200, 50)
	before := r.farClients(t)
	for _, k := range []string{"ctrl+b", "i"} {
		mustCLI(t, r.near, "send-keys", "-s", "here", k)
	}
	if err := term.WaitForText("A key that send-keys or a tape typed does not act for you.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a client that send-keys drove does not say why it shows no conversation: %v\n%s", err, term.Snapshot())
	}
	stayTrue(t, "a client that send-keys drove read the far conversation", 2*time.Second, func() (bool, string) {
		return !strings.Contains(term.Screen().Text(), secret) && len(newClients(before, r.farClients(t))) <= 1, term.Snapshot()
	})
	_ = term.Close()

	term = r.client(t, 200, 50)
	openAgents(t, term)
	waitText(t, term, "the conversation once the table allows it", secret)
	sendKeys(t, term, tuitest.Ctrl(']'))
	waitUntil(t, "ctrl+] did not open the pane on the far machine", uiTimeout, func() (bool, string) {
		out := mustCLI(t, r.far, "list-clients", "--json")
		return strings.Contains(out, `"work"`), out + term.Snapshot()
	})
}

// TestRemoteThreadOfAnOlderHost shows the agent of a host on a released
// version (TUIOS_E2E_OLD_BIN) with no attach, over ssh.
func TestRemoteThreadOfAnOlderHost(t *testing.T) {
	old := os.Getenv("TUIOS_E2E_OLD_BIN")
	if old == "" {
		t.Skip("set TUIOS_E2E_OLD_BIN to a tuios of the previous minor release")
	}
	base, remote := t.TempDir(), remoteMachine(t)
	useShippedLooks(base)
	env := []string{"TUIOS_SSH=" + writeFakeSSHTo(t, base, remote)}
	writeOneHostConfig(t, base, old)
	killDaemon(t, remote)
	oldCLI := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(old, args...)
		cmd.Dir = workDirIn(t, remote)
		cmd.Env = trpEnv(remote)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("old %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	oldCLI("", "new", "work", "--detach")
	path := filepath.Join(atProjects(remote), "src-api", "9a1f0c2e.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, cardsTranscript(t, time.Now(), false), 0o600); err != nil {
		t.Fatal(err)
	}
	oldCLI("", "set-window", "-s", "work", "-w", "0", "--name", "header-fix")
	oldCLI(string(hookPayload(path, "9a1f0c2e")), "agent-hook", "claude-code", "--session", "work", "--window", "header-fix")
	oldCLI("", "set-agent-state", "working", "-s", "work", "-w", "header-fix", "--harness", "claude-code")
	killDaemon(t, base)
	if out, err := tuiosCLIEnv(t, base, env, "new", "here", "--detach"); err != nil {
		t.Fatalf("start this machine's daemon: %v\n%s", err, out)
	}
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")
	for _, sz := range []struct {
		name       string
		cols, rows int
	}{{"80", 80, 30}, {"200", 200, 50}} {
		term := trpThreadRig{near: base, env: env}.client(t, sz.cols, sz.rows)
		openAgents(t, term)
		err := term.WaitForText("Now fix the padding.", uiTimeout)
		_ = term.WaitStable(uiTimeout)
		saveCockpitFrames(t, term, "remote-older-"+sz.name)
		if err != nil {
			t.Fatalf("ASSERTION: the thread of an agent on an older host did not show: %v\n%s", err, term.Snapshot())
		}
		_ = term.Close()
	}
}
