package phone

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestDirectReports(t *testing.T) {
	// A second lead has the same window ID on a different machine. The
	// machine filter on Agents must not hide a direct report.
	var local, remote []dc.Agent
	if err := json.Unmarshal([]byte(`[
 {"session":"a","window_id":"lead","state":"idle"},
 {"session":"b","window_id":"one","state":"working","started_by":{"session":"a","window":"lead"}},
 {"session":"b","window_id":"two","state":"done","parent":{"session":"a","window":"lead"}},
 {"session":"c","window_id":"nested","state":"working","parent":{"session":"b","window":"one"},"root":{"session":"a","window":"lead"}},
 {"session":"b","window_id":"shell","state":"none","started_by":{"window":"lead"}},
 {"session":"b","window_id":"gone","state":"idle","parent":{"window":"lead","gone":true},"started_by":{"window":"lead"}},
 {"session":"b","window_id":"other","state":"working"}
 ]`), &local); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`[
 {"session":"a","window_id":"lead","state":"idle"},
 {"session":"b","window_id":"three","state":"needs_input","link_lead":{"machine":"studio","window":"lead","pinned":true}},
 {"session":"a","window_id":"four","state":"working","parent":{"session":"a","window":"lead"}}
 ]`), &remote); err != nil {
		t.Fatal(err)
	}
	ms := []Machine{{Name: "studio", State: appui.State{Agents: local}}, {Name: "laptop", State: appui.State{Agents: remote}}}
	a := App{snap: Snapshot{Machines: ms}}
	l := BuildAgents(ms, "studio", "")
	if leads := a.takeLeads(&l); len(leads) != 2 || l.Count() != len(local)-2 {
		t.Fatalf("leads %v, remaining %v", leads, l)
	}
	workers := a.workers(Route{Machine: "studio", Window: "lead"})
	if workers.Count() != 3 || len(workers[appui.GroupWorking]) != 1 || len(workers[appui.GroupDone]) != 1 || workers.First().Window() != "three" || workers.First().Machine != "laptop" {
		t.Fatalf("reports %v", workers)
	}
	if other := a.workers(Route{Machine: "laptop", Window: "lead"}); other.Count() != 1 || other.First().Window() != "four" {
		t.Fatalf("other lead %v", other)
	}
}

func TestUpdatesFollowOnlyDirectMail(t *testing.T) {
	r := Route{Machine: "studio", Session: "atlas", Window: "lead"}
	var l AgentList
	l[appui.GroupWorking] = []Row{{Machine: "studio", Agent: &dc.Agent{Window: "one"}}, {Machine: "desk", Agent: &dc.Agent{Window: "two"}}}
	const ms = int64(time.Millisecond)
	msgs := []dc.Message{
		{From: "one", To: "lead", SentAt: ms},
		{From: "one", To: "lead", SentAt: 11 * ms, ReadAt: 21 * ms},
		{From: "lead", To: "one", SentAt: 12 * ms},
		{From: "other", To: "lead", SentAt: 13 * ms},
		{From: "one", To: "lead", SentAt: 14 * ms, Held: true},
		{From: "one", To: "lead", SentAt: 15 * ms, Unread: true},
		{From: "one", To: "human", SentAt: 16 * ms},
		{OriginPane: "two", OriginLink: "desk", To: "lead", SentAt: 17 * ms},
		{OriginPane: "two", OriginLink: "other", To: "lead", SentAt: 18 * ms},
		{From: "one", To: "lead", SentAt: 31 * ms},
	}
	blocks := []appui.Block{{Kind: appui.BlockPrompt, Entry: appui.Entry{At: 10}}, {Kind: appui.BlockProse, Key: "a", Entry: appui.Entry{At: 20}}, {Kind: appui.BlockProse, Key: "b", Entry: appui.Entry{At: 30}}}
	got := updatesByReply(r, l, msgs, blocks)
	if len(got) != 2 || len(got["a"]) != 2 || got["a"][1].pane.machine != "desk" || len(got["b"]) != 1 || got["b"][0].at != 21 {
		t.Fatalf("updates %v", got)
	}
}

func TestWorkerReviewAndBack(t *testing.T) {
	for _, wh := range [][2]int{{390, 844}, {1024, 768}} {
		r := safeApp(t, wh[0], wh[1], heldBash("hold", "make …"))
		r.b.err = nil
		const command = "make publish REGION=coast"
		r.b.approval = dc.Approval{RequestID: "hold", Target: command}
		r.b.set(func(m *Machine) {
			m.State.Agents[0].StartedBy = &dc.PaneRef{Session: "atlas", Window: "lead"}
			m.State.Agents = append(m.State.Agents, dc.Agent{Window: "lead", Session: "atlas", Name: "forecast", State: dc.AgentIdle, Harness: "codex"})
			m.State.Refreshed = r.now
		})
		r.a.OpenAgent("devbox", "atlas", "lead")
		frames(r.tt)
		click(t, r.tt, "Show workers")
		click(t, r.tt, "Review request")
		until(t, r.tt, "missing full command", func() bool { return r.tt.HasText(command) })
		if !r.tt.HasText("devbox") || !r.tt.HasText("reader") {
			t.Fatal("missing agent or machine")
		}
		click(t, r.tt, "Allow once")
		until(t, r.tt, "sheet did not close", func() bool { return r.a.sheet == nil })
		if got := r.b.sentAnswers(); len(got) != 1 || got[0].Request != "hold" || got[0].Decision != dc.DecideOnce {
			t.Fatalf("answers %v", got)
		}
		click(t, r.tt, "Open conversation with reader on devbox")
		if r.a.top().Window != "w1" {
			t.Fatal("worker did not open")
		}
		click(t, r.tt, "Back")
		if r.a.top().Window != "lead" || r.a.top().Kind != routeTalk {
			t.Fatalf("back opened %v", r.a.top())
		}
		r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
		r.now = r.now.Add(8 * time.Minute)
		frames(r.tt)
		if !r.tt.HasText("Last updated 8m ago") {
			t.Fatalf("missing age: %v", r.tt.Texts())
		}
		r.b.set(func(m *Machine) { m.Status.State = dc.TransportUp; m.State.Agents[0].StartedBy = nil })
		frames(r.tt)
		if _, ok := r.tt.Access("Show workers"); ok || r.tt.HasText("Leads") {
			t.Fatal("lead UI remains after the last worker left")
		}
	}
}

func TestColdStartShowsOnlySavedWorkers(t *testing.T) {
	d := disk{files: map[string][]byte{}}
	b := new(safeBackend)
	b.machine = Machine{Name: "studio", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{
		Up: true, Refreshed: time.Now(), Agents: []dc.Agent{
			{Session: "a", Window: "lead", Name: "forecast", State: dc.AgentIdle},
			{Session: "a", Window: "worker", Name: "port", State: dc.AgentWorking, Message: "private task", StartedBy: &dc.PaneRef{Session: "a", Window: "lead"}},
			{Session: "a", Window: "other", Name: "other", State: dc.AgentWorking, StartedBy: &dc.PaneRef{Window: "missing"}},
		},
		Items: []dc.AttentionItem{{Session: "a", Window: "worker", Kind: dc.AttentionApproval, RequestID: "private request"}},
	}}
	a := New(b, d.hooks(), Settings{})
	a.snap = b.Snapshot()
	a.rememberWorkers()
	b.machine = Machine{Name: "studio", Status: dc.TransportStatus{State: dc.TransportDown}}
	a = New(b, d.hooks(), Settings{})
	a.snap = b.Snapshot()
	a.rememberWorkers()
	st := a.snap.Machines[0].State
	if st.Refreshed.IsZero() || len(st.Items) != 0 || len(st.Agents) != 2 || st.Agents[1].Message != "" || len(a.workers(Route{Machine: "studio", Window: "lead"})[appui.GroupNeeds]) != 1 {
		t.Fatalf("restored %v", st)
	}
	a.snap = Snapshot{}
	a.rememberWorkers()
	if len(a.roster.saved) != 0 {
		t.Fatal("forgotten machine remains in the saved roster")
	}
}
