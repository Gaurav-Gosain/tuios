//go:build linux || darwin

package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

type leadLinkRig struct {
	hub, far    *Daemon
	hubConfig   *DaemonConfig
	farSocket   string
	hubSocket   string
	hubSess     *Session
	lead, other string
	worker      string
}

func startLeadLinkRig(t *testing.T, pinned, pair string) *leadLinkRig {
	t.Helper()
	skipWithoutPeerPID(t)
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	dir, err := os.MkdirTemp("", "far")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	far := &farSide{socket: filepath.Join(dir, "s")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatalf("start the far daemon: %v", err)
	}
	t.Cleanup(far.daemon.Stop)
	far.daemon.SetLinkPolicies(map[string]config.HostConfig{
		"laptop": {Allow: config.DefaultLinkAllow, Pair: pair},
		"phone":  {Allow: config.DefaultLinkAllow},
		"*":      {Allow: config.DefaultLinkAllow},
	})
	cfg := &DaemonConfig{
		Version:            "hub",
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "build", Addr: "unused"}},
		HostDial: far.openDialer(func(open federation.StreamOpen) (net.Conn, error) {
			open.From = "laptop"
			return DialForLink(far.socket, open, pinned, pair)
		}),
	}
	hub := NewDaemon(cfg)
	if err := hub.Start(); err != nil {
		t.Fatalf("start the hub daemon: %v", err)
	}
	t.Cleanup(hub.Stop)
	hubSocket, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	r := &leadLinkRig{hub: hub, hubConfig: cfg, far: far.daemon, farSocket: far.socket, hubSocket: hubSocket}
	makeSessionWithWindow(t, far.daemon, "crew")
	r.hubSess, r.lead, r.other = twoWindowSession(t, hub, "leads")
	for _, w := range []string{r.lead, r.other} {
		setAgentState(t, dialVerb(t, hubSocket), "leads", w, string(AgentStateIdle), "", "ready")
	}
	waitForHostUp(t, hub, "build")
	return r
}

func (r *leadLinkRig) fromPane(t *testing.T, window, verb string, params map[string]any) map[string]any {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	runInPane(t, r.hub, r.hubSess, window, helperCommand(t, r.hubSocket, out, "host-verb", hostVerb(verb, params)))
	return parseHelper(t, waitHelper(t, out))
}

func (r *leadLinkRig) startWorker(t *testing.T, window string) string {
	t.Helper()
	res := result(t, r.fromPane(t, window, "start-agent", map[string]any{"session": "crew", "agent": "sleep 600", "name": "worker", "no_wait": true}))
	r.worker, _ = res["window_id"].(string)
	if r.worker == "" {
		t.Fatalf("no worker started: %v", res)
	}
	return r.worker
}

func (r *leadLinkRig) mail(text string) map[string]any {
	return map[string]any{"session": "crew", "to": r.worker, "from": r.lead, "from_host": "laptop", "text": text}
}

func (r *leadLinkRig) read(t *testing.T, text string) map[string]any {
	t.Helper()
	res := result(t, callVerb(t, dialVerb(t, r.farSocket), "read-agent-messages", map[string]any{"session": "crew", "to": r.worker, "peek": true}))
	msgs, _ := res["messages"].([]any)
	for _, m := range msgs {
		if m := m.(map[string]any); m["text"] == text {
			return m
		}
	}
	t.Fatalf("the worker has no mail %q: %v", text, msgs)
	return nil
}

func (r *leadLinkRig) wantMark(t *testing.T, text, link string) {
	t.Helper()
	m := r.read(t, text)
	got, _ := m["lead_link"].(string)
	lead, _ := m["from_lead"].(bool)
	if got != link || lead != (link == LeadLinkPinned) {
		t.Errorf("ASSERTION: mail %q reads lead_link %q and from_lead %v, want lead_link %q: %v", text, got, lead, link, m)
	}
}

func (r *leadLinkRig) stated(t *testing.T, open federation.StreamOpen, pinned, pair string) *verbConn {
	t.Helper()
	conn, err := DialForLink(r.farSocket, open, pinned, pair)
	if err != nil {
		t.Fatalf("dial the far daemon: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &verbConn{conn: conn, r: bufio.NewReader(conn)}
}

// TestTheLeadOverAPinnedLinkIsMarked: mail from the pane that started a worker
// on another machine reads "from your lead" there, with the pinned machine
// name and not the one that the sender claims.
func TestTheLeadOverAPinnedLinkIsMarked(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "PAIRING")
	r.startWorker(t, r.lead)
	p := r.mail("assignment")
	p["from_host"] = "somewhere-else"
	result(t, r.fromPane(t, r.lead, "send-agent-message", p))
	r.wantMark(t, "assignment", LeadLinkPinned)
	if m := r.read(t, "assignment"); m["origin_host"] != "laptop" || m["origin_pane"] != r.lead {
		t.Errorf("ASSERTION: the mail names host %v and pane %v, want laptop and %s", m["origin_host"], m["origin_pane"], r.lead)
	}
}

// TestTheLeadOverAnUnpinnedLinkIsOnlyNews: a machine that is not pinned names
// itself, so its lead gets the news mark and never "from your lead".
func TestTheLeadOverAnUnpinnedLinkIsOnlyNews(t *testing.T) {
	r := startLeadLinkRig(t, "", "")
	r.startWorker(t, r.lead)
	result(t, r.fromPane(t, r.lead, "send-agent-message", r.mail("assignment")))
	r.wantMark(t, "assignment", LeadLinkUnpinned)
	msgs := r.far.agents.unreadFor(sidOf(r.far, "crew"), r.worker)
	text, _ := composeTypedMail(msgs, len(msgs), "crew", r.worker, "", "", "fixed")
	if strings.Contains(text, "from your lead") || !strings.Contains(text, LeadLinkNote) || !strings.Contains(text, "on laptop") {
		t.Errorf("ASSERTION: the typed mail does not say what the mark is worth:\n%s", text)
	}
}

// TestAnotherPaneOfTheLeadsMachineIsNotTheLead: the other pane says that it is
// the lead in from, and the daemon there states the pane that really called.
func TestAnotherPaneOfTheLeadsMachineIsNotTheLead(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "")
	r.startWorker(t, r.lead)
	result(t, r.fromPane(t, r.other, "send-agent-message", r.mail("claims the lead")))
	r.wantMark(t, "claims the lead", "")
	if m := r.read(t, "claims the lead"); m["origin_pane"] != r.other {
		t.Errorf("the mail is from pane %v, want %s", m["origin_pane"], r.other)
	}
}

// TestTheHubStatesOnlyAPaneThatItFound: a process that left its pane and names
// the lead's pane in its environment is not the lead, and it opens no
// connection to another machine. open-host-connection takes no pane from its
// caller.
func TestTheHubStatesOnlyAPaneThatItFound(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "")
	r.startWorker(t, r.lead)

	raw := detachedAnswer(t, r.hubSocket, "host-verb", r.lead, hostVerb("send-agent-message", r.mail("names the lead in its environment")))
	if !strings.HasPrefix(raw, "open: open-host-connection is refused") {
		t.Errorf("ASSERTION: a process that only names the lead's pane got %q", raw)
	}
	if n := len(r.far.agents.unreadFor(sidOf(r.far, "crew"), r.worker)); n != 0 {
		t.Errorf("ASSERTION: the worker has %d messages of a process that only names its lead", n)
	}

	resp := callVerb(t, dialVerb(t, r.hubSocket), "open-host-connection", map[string]any{"host": "build", "pane": r.lead})
	mustRefuse(t, resp, ErrVerbInvalidParams, "open-host-connection with a pane from its caller")
}

// TestAnotherMachineIsNotTheLead: the pane id alone is worth nothing. The mark
// needs the machine and the pairing that the start had. One of them differs at a
// time.
func TestAnotherMachineIsNotTheLead(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "PAIRING")
	r.startWorker(t, r.lead)
	send := func(text, from, pinned, pair string) {
		t.Helper()
		c := r.stated(t, federation.StreamOpen{From: from, Pane: r.lead, PaneAgent: true}, pinned, pair)
		result(t, sendJSON(t, c, 1, r.mail(text)))
	}
	policies := func(phone, laptop string) {
		r.far.SetLinkPolicies(map[string]config.HostConfig{
			"laptop": {Allow: config.DefaultLinkAllow, Pair: laptop},
			"phone":  {Allow: config.DefaultLinkAllow, Pair: phone},
			"*":      {Allow: config.DefaultLinkAllow},
		})
	}
	policies("PAIRING", "PAIRING")
	send("the lead itself", "laptop", "laptop", "PAIRING")
	r.wantMark(t, "the lead itself", LeadLinkPinned)
	send("only the machine differs", "laptop", "phone", "PAIRING")
	r.wantMark(t, "only the machine differs", "")
	policies("PAIRING", "LATER")
	send("only the pairing differs", "laptop", "laptop", "LATER")
	r.wantMark(t, "only the pairing differs", "")
}

// TestAnUnpinnedMachineIsNotAPinnedLead: the worker started over a pinned link
// that has no pairing, so only the pin differs.
func TestAnUnpinnedMachineIsNotAPinnedLead(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "")
	r.startWorker(t, r.lead)
	for pinned, mark := range map[string]string{"laptop": LeadLinkPinned, "": ""} {
		text := "pinned as " + strconv.Quote(pinned)
		c := r.stated(t, federation.StreamOpen{From: "laptop", Pane: r.lead, PaneAgent: true}, pinned, "")
		result(t, sendJSON(t, c, 1, r.mail(text)))
		r.wantMark(t, text, mark)
	}
}

// TestAPaneIsNamedOnlyInTheFirstLine: the bytes of the other machine come
// after the proxy's link-peer, and cannot name a pane again.
func TestAPaneIsNamedOnlyInTheFirstLine(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "")
	r.startWorker(t, r.lead)
	c := r.stated(t, federation.StreamOpen{Pane: r.other}, "laptop", "")
	again := callVerb(t, c, "link-peer", map[string]any{"peer": "laptop", "pinned": true, "pane": r.lead, "pane_agent": true})
	mustRefuse(t, again, ErrVerbForbidden, "a second link-peer")
	p := r.mail("after a second link-peer")
	p["pane"] = r.lead
	mustRefuse(t, sendJSON(t, c, 2, p), ErrVerbInvalidParams, "a send that names its own pane")
	delete(p, "pane")
	result(t, sendJSON(t, c, 3, p))
	r.wantMark(t, "after a second link-peer", "")
}

// TestAPaneCannotUseTheLinkSocketToBeALead: the link sockets are for the
// proxy, so a pane on the worker's machine cannot state a pane there. The
// daemon closes the connection after its answer, so a write can fail before the
// answer is read. Such a try says nothing and is made again.
func TestAPaneCannotUseTheLinkSocketToBeALead(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "")
	r.startWorker(t, r.lead)
	sess := r.far.manager.GetSession("crew")
	pane := sess.GetState().Windows[0].ID
	req := hostVerb("link-peer", map[string]any{"peer": "laptop", "pinned": true, "pane": r.lead, "pane_agent": true})
	for range 10 {
		out := filepath.Join(t.TempDir(), "out")
		runInPane(t, r.far, sess, pane, helperCommand(t, LinkSocketPath(r.farSocket), out, "send", req))
		raw := waitHelper(t, out)
		if strings.HasPrefix(raw, "read: ") || strings.HasPrefix(raw, "write: ") {
			continue
		}
		if !strings.Contains(raw, errLinkFromPane) {
			t.Errorf("ASSERTION: a pane on the link socket got %s", raw)
		}
		return
	}
	t.Error("ASSERTION: the daemon closed the link socket ten times and never said why")
}

// TestAReplacedPaneIsNotTheLead: a new pane where the lead's was has another
// id, and mail that waited for the link goes without a pane once its pane is
// gone.
func TestAReplacedPaneIsNotTheLead(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "")
	r.startWorker(t, r.lead)
	result(t, callVerb(t, dialVerb(t, r.hubSocket), "close-window", map[string]any{"session": "leads", "window": r.lead}))
	res := result(t, callVerb(t, dialVerb(t, r.hubSocket), "new-window", map[string]any{"session": "leads", "name": "leads"}))
	id, _ := res["window_id"].(string)
	if id == "" || id == r.lead {
		t.Fatalf("no new pane: %v", res)
	}
	result(t, r.fromPane(t, id, "send-agent-message", r.mail("from the new pane")))
	r.wantMark(t, "from the new pane", "")

	raw, _ := json.Marshal(r.mail("queued by a pane that closed"))
	if _, err := r.hub.outbox.call("build", r.lead, raw); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	r.wantMark(t, "queued by a pane that closed", "")
	raw, _ = json.Marshal(r.mail("queued by a live pane"))
	if _, err := r.hub.outbox.call("build", r.other, raw); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if m := r.read(t, "queued by a live pane"); m["origin_pane"] != r.other {
		t.Errorf("ASSERTION: mail that waited for the link lost its pane: %v", m)
	}
}

// TestTheLeadOverALinkSurvivesARestart: a restored worker keeps its lead, for
// that machine and pane only, and a client's state push cannot change it.
func TestTheLeadOverALinkSurvivesARestart(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	lead := &LinkLead{Stated: true, Machine: "laptop", Window: "lead-pane", Pinned: true, Pair: pairDigest("PAIRING")}
	if err := SaveSessionForResurrection(&SessionState{
		Name: "crew", CurrentWorkspace: 1, Width: 120, Height: 40,
		Windows: []WindowState{{ID: "worker", Title: "worker", Width: 60, Height: 40, Workspace: 1, PTYID: "gone", Cwd: t.TempDir(), LinkLead: lead}},
	}); err != nil {
		t.Fatal(err)
	}
	d := NewDaemon(&DaemonConfig{})
	d.restoreAllSessions()
	t.Cleanup(d.manager.Shutdown)
	sess := d.manager.GetSession("crew")
	if sess == nil {
		t.Fatal("the session was not restored")
	}
	got := func() *LinkLead { return sess.GetState().Windows[0].LinkLead }
	if l := got(); l == nil || *l != *lead {
		t.Fatalf("ASSERTION: the restored worker has the lead %+v, want %+v", l, lead)
	}
	push := sess.GetState()
	push.Windows[0].LinkLead = &LinkLead{Machine: "evil", Window: "x", Pinned: true}
	sess.UpdateState(push)
	if l := got(); l == nil || *l != *lead {
		t.Errorf("ASSERTION: a client's state push changed the lead to %+v", l)
	}
	for _, tc := range []struct {
		from LinkLead
		want string
	}{
		{*lead, LeadLinkPinned},
		{LinkLead{Stated: true, Machine: "laptop", Window: "new-pane", Pinned: true, Pair: lead.Pair}, ""},
	} {
		if mark := d.leadLinkOf(got(), tc.from); mark != tc.want {
			t.Errorf("ASSERTION: %+v is marked %q, want %q", tc.from, mark, tc.want)
		}
	}
}

// TestANamedLeadGetsNewsOnly: a caller on another machine names the pane that
// starts an agent. That pane gets the news. Its mail has no mark, and it does
// not replace the pane that the other daemon found.
func TestANamedLeadGetsNewsOnly(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	stated := LinkLead{Stated: true, Machine: "laptop", Window: "found", Pinned: true, Pair: "p"}
	named := &LinkLead{Machine: "laptop", Window: "named", Pinned: true, Pair: "p", Session: "leads", As: "box"}
	byName := &paneOpener{}
	byName.toldBy(named, false)
	from := stated
	from.Window = "named"
	if l := byName.linkLead; l != named || !byName.agent || byName.depth != 1 || d.leadLinkOf(l, from) != "" {
		t.Errorf("a named lead gives %+v at depth %d, and the mark %q", l, byName.depth, d.leadLinkOf(l, from))
	}
	found := &paneOpener{linkLead: &stated, depth: 1, agent: true}
	found.toldBy(named, false)
	if l := found.linkLead; l.Window != "found" || !l.Stated || l.Session != "leads" || l.As != "box" || d.leadLinkOf(l, stated) != LeadLinkPinned {
		t.Errorf("a named pane changed the lead that the daemon found: %+v", l)
	}
	person := &paneOpener{person: true}
	if person.toldBy(named, true); person.linkLead != nil || person.agent {
		t.Errorf("a start by the person has the lead %+v", person.linkLead)
	}
}

// TestTheLeadsDaemonRestarts: the daemon of the lead stops, starts again and
// restores its panes. New mail from the lead's pane keeps the mark, and mail
// from the other restored pane gets none.
func TestTheLeadsDaemonRestarts(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "PAIRING")
	r.startWorker(t, r.lead)
	if err := SaveSessionForResurrection(r.hubSess.ResurrectionState()); err != nil {
		t.Fatal(err)
	}
	saved, err := LoadResurrectionState("leads")
	if err != nil {
		t.Fatal(err)
	}
	r.hub.Stop()
	r.hub = NewDaemon(r.hubConfig)
	if err := r.hub.Start(); err != nil {
		t.Fatalf("start the hub daemon again: %v", err)
	}
	t.Cleanup(r.hub.Stop)
	if r.hubSess, err = r.hub.restoreSession(saved); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{r.lead, r.other} {
		setAgentState(t, dialVerb(t, r.hubSocket), "leads", w, string(AgentStateIdle), "", "ready")
	}
	waitForHostUp(t, r.hub, "build")
	for window, mark := range map[string]string{r.lead: LeadLinkPinned, r.other: ""} {
		text := "after the restart from " + window
		result(t, r.fromPane(t, window, "send-agent-message", r.mail(text)))
		r.wantMark(t, text, mark)
	}
}

// TestAShellPaneIsNoLead: only an agent's pane leads, as on one machine.
func TestAShellPaneIsNoLead(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "")
	c := r.stated(t, federation.StreamOpen{Pane: r.lead}, "laptop", "")
	res := result(t, callVerb(t, c, "start-agent", map[string]any{"session": "crew", "agent": "sleep 600", "no_wait": true}))
	w, ok := findWindowState(r.far.manager.GetSession("crew").GetState(), fmt.Sprint(res["window_id"]))
	if !ok || w.LinkLead != nil {
		t.Errorf("ASSERTION: a pane with no agent became the lead: %+v", w.LinkLead)
	}
}
