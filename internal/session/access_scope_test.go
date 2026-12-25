package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// TestAnAgentThatEndsDuringAnUpgradeLosesItsAccess: the new daemon of a live
// upgrade reads the access file before the panes start. An agent that ended
// before the read, and one that ends between the read and the first request,
// get nothing back, and their open requests end.
func TestAnAgentThatEndsDuringAnUpgradeLosesItsAccess(t *testing.T) {
	for what, before := range map[string]bool{"before the read": true, "after the read": false} {
		t.Run(what, func(t *testing.T) {
			f := newAccessFixture(t)
			pane := f.pane("web", GrantRead)
			f.works(pane, "codex")
			result(t, f.say(f.open(pane, "write"), "For this task, until the agent ends"))
			f.open(pane, "files")

			f.d.access.mu.Lock()
			f.d.access.records = nil
			f.d.access.held.Store(0)
			f.d.setExtraLocked(pane)
			f.d.access.mu.Unlock()

			end := func() {
				if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateNone, Source: AgentSourceScreen}); err != nil {
					t.Fatal(err)
				}
			}
			if before {
				end()
				time.Sleep(200 * time.Millisecond * testDeadlineScale)
				f.d.readAccess(true)
			} else {
				f.d.readAccess(true)
				if !f.holds(pane, GrantWrite) {
					t.Fatal("the read did not give the access back while the agent runs")
				}
				end()
			}
			f.until("the access is gone", func() bool { return !f.holds(pane, GrantWrite) })
			f.d.reopenAccess()
			f.until("nothing is left of the agent", func() bool { return f.entry(pane, "write") == nil && f.entry(pane, "files") == nil })
		})
	}
}

// TestAccessEndsWithTheAgentProcess: the access that a process got is not in
// force from the moment that the process ends, with no event from the pane.
// A daemon that reads the file later does not give it back.
func TestAccessEndsWithTheAgentProcess(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	f.works(pane, "codex")
	id := f.open(pane, "write")
	agent := exec.Command("sleep", "60")
	if err := agent.Start(); err != nil {
		t.Skip("no sleep: ", err)
	}
	proc := readHarnessProc(agent.Process.Pid)
	if !proc.timed {
		_ = agent.Process.Kill()
		_ = agent.Wait()
		t.Skip("no start times on this system")
	}
	f.d.access.mu.Lock()
	r := f.d.access.requestLocked(id)
	r.PID, r.Start = proc.pid, proc.start
	f.d.access.mu.Unlock()
	result(t, f.say(id, "For this task, until the agent ends"))
	held := f.holds(pane, GrantWrite)
	_ = agent.Process.Kill()
	_ = agent.Wait()
	if !held {
		t.Fatal("the agent did not get the access")
	}
	if f.holds(pane, GrantWrite) || f.entry(pane, "write") != nil {
		t.Error("the process ended, and the access is still in force")
	}
	f.d.access.mu.Lock()
	f.d.access.records = nil
	f.d.access.mu.Unlock()
	f.d.loadAccess(true)
	if f.holds(pane, GrantWrite) {
		t.Error("the next daemon gave the access back")
	}
}

// TestTheProgramThatAsksIsFound: the program is the outermost one under the
// root of the pane that is not a shell, and never the command that asks. A
// caller outside the pane gives none.
func TestTheProgramThatAsksIsFound(t *testing.T) {
	pids := filepath.Join(t.TempDir(), "pids")
	cmd := exec.Command("sh", "-c", "sh -c 'echo $$ >"+pids+"; exec sleep 60'; :")
	if err := cmd.Start(); err != nil {
		t.Skip("no sh: ", err)
	}
	inner := 0
	t.Cleanup(func() {
		if p, err := os.FindProcess(inner); inner > 1 && err == nil {
			_ = p.Kill()
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); inner == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		data, _ := os.ReadFile(pids)
		if n := len(data); n > 0 && data[n-1] == '\n' {
			inner, _ = strconv.Atoi(string(data[:n-1]))
		}
	}
	if inner == 0 {
		t.Fatal("the inner shell did not start")
	}
	if got := programAbove(inner, cmd.Process.Pid); got != 0 {
		t.Errorf("a command typed at the shell has the program %d above it, want none", got)
	}
	if got := programAbove(inner, os.Getpid()); got != os.Getpid() {
		t.Errorf("the program above a child of this test is %d, want %d", got, os.Getpid())
	}
	if got := programAbove(os.Getpid(), cmd.Process.Pid); got != 0 {
		t.Errorf("a caller outside the pane has the program %d", got)
	}
}

// TestAccessOfAPaneThatIsGoneIsNotInForce: after a cold restart, an "Always"
// record whose pane is there is in force and in the list. One whose pane is
// gone is neither, and the file drops it.
func TestAccessOfAPaneThatIsGoneIsNotInForce(t *testing.T) {
	f := newAccessFixture(t)
	const gone = "0f0f0f0f-0000-4000-8000-000000000001"
	here := f.pane("web", GrantRead)
	var saved []*accessRecord
	for i, window := range []string{gone, here} {
		saved = append(saved, &accessRecord{
			ID: "r" + strconv.Itoa(i), State: AccessAllowed, Kind: AccessPane, Access: config.PaneGrantWrite,
			Scope: AccessAlways, Window: window, At: time.Now().UnixNano(),
		})
	}
	data, err := jsonx.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(accessPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	f.d.access.file.wait()
	if err := os.WriteFile(accessPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.access.mu.Lock()
	f.d.access.records = nil
	f.d.access.mu.Unlock()
	f.d.loadAccess(false)

	if f.d.manager.grants.extraOf(gone).grants != 0 || f.entry(gone, "write") != nil {
		t.Error("a pane that is not there holds write")
	}
	if !f.holds(here, GrantWrite) || f.entry(here, "write") == nil {
		t.Error("the pane that is there lost its access, or the list does not show it")
	}
	f.d.access.file.wait()
	data, err = os.ReadFile(accessPath())
	if err != nil {
		t.Fatal(err)
	}
	var kept []*accessRecord
	if err := jsonx.Unmarshal(data, &kept); err != nil || len(kept) != 1 || kept[0].Window != here {
		t.Errorf("the file holds %d records (%v), want only the pane that is there", len(kept), err)
	}
}

func (f *accessFixture) machines(connections, each int, pinned bool, nonce string) (opened int) {
	f.t.Helper()
	for i := range connections {
		for j := range each {
			name := strconv.Itoa(i) + "-" + strconv.Itoa(j)
			cs := &connState{clientID: "link" + strconv.Itoa(i), viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "guest" + name}
			if pinned {
				cs.linkPeer, cs.linkPinned, cs.linkPair = "box"+name, true, "this pairing"
			}
			if _, verr := f.d.requestMachineAccess(cs, config.LinkAllowRespond, nonce, ""); verr == nil {
				opened++
			} else if verr.Code != ErrVerbRateLimited {
				f.t.Fatal(verr)
			}
		}
	}
	return opened
}

// TestMachinesLeavePlacesForThisMachine: one link connection holds 3 requests
// whatever names it gives. Machines without a checked key hold 8 in all, and all
// machines hold 16, so a pane here can always ask.
func TestMachinesLeavePlacesForThisMachine(t *testing.T) {
	f := newAccessFixture(t)
	nonce := attachTUI(t, LinkHumanSocketPath(f.sp), "crew").HumanNonce()
	if n := f.machines(1, 10, false, nonce); n != accessMaxPerLink {
		t.Errorf("one connection opened %d requests, want %d", n, accessMaxPerLink)
	}
	f.machines(30, 3, false, nonce)
	open := func() (n int) {
		for _, e := range f.entries() {
			if e.Kind == AccessMachine && e.State == AccessOpen {
				n++
			}
		}
		return n
	}
	if n := open(); n != accessMaxUnpinned {
		t.Errorf("machines with no checked key hold %d requests, want %d", n, accessMaxUnpinned)
	}
	table := map[string]string{}
	for i := range 30 {
		for j := range 3 {
			table["box"+strconv.Itoa(i)+"-"+strconv.Itoa(j)] = "this pairing"
		}
	}
	f.d.linkTableNames.Store(&table)
	f.machines(30, 3, true, nonce)
	if n := open(); n != accessMaxMachines {
		t.Errorf("machines hold %d open requests, want %d", n, accessMaxMachines)
	}
	f.open(f.pane("web", GrantRead), "write")
}

// TestAnOfferThatFindsNoPlaceSaysSo: with no place left, a child that waits
// opens no offer, and the lead gets one message that says so. When a request
// ends, the offer opens.
func TestAnOfferThatFindsNoPlaceSaysSo(t *testing.T) {
	f := newAccessFixture(t)
	f.d.access.mu.Lock()
	for i := range accessMaxOpen {
		f.d.access.records = append(f.d.access.records, &accessRecord{ID: strconv.Itoa(i), State: AccessOpen, Kind: AccessPane, Access: "write", Window: "gone" + strconv.Itoa(i)})
	}
	f.d.access.held.Store(accessMaxOpen)
	f.d.access.mu.Unlock()
	f.d.childWaitLook(f.window)
	f.d.childWaitLook(f.window)
	if n := f.mailTo(f.lead, "tuios could not ask the person for you"); n != 1 {
		t.Errorf("the lead got %d messages that tuios could not ask, want 1", n)
	}
	if f.offer() != nil {
		t.Fatal("an offer opened with no place left")
	}
	f.d.endPaneAccess("gone1", func(*accessRecord) bool { return true })
	f.until("the offer opens when a place is free", func() bool { return f.offer() != nil })
}

func (f *accessFixture) mailTo(window, subject string) (n int) {
	f.t.Helper()
	f.d.agents.mu.Lock()
	defer f.d.agents.mu.Unlock()
	for _, m := range f.d.agents.box(sidOf(f.d, "crew")).msgs {
		if m.To == window && strings.Contains(m.Subject+" "+m.Text, subject) {
			n++
		}
	}
	return n
}
