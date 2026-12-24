//go:build mygo0

package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func askItem(id, window, kind string) dc.AttentionItem {
	return dc.AttentionItem{ID: id, Kind: kind, Session: "web", Window: window, Name: "agent " + id, Harness: "claude-code", Summary: "Which port?"}
}

func (r *safeRig) screen(t *testing.T, what string, want map[string]bool) {
	t.Helper()
	frames(r.tt)
	for id, on := range want {
		if got, known := r.a.OnScreen("devbox", id); !known || got != on {
			t.Fatalf("%s: request %s is on the screen %v (known %v), want %v", what, id, got, known, on)
		}
	}
}

// TestWhatIsOnTheScreen: a request counts as seen only where the person can
// read it.
func TestWhatIsOnTheScreen(t *testing.T) {
	for _, size := range [][2]int{{390, 844}, {1280, 800}} {
		r := safeApp(t, size[0], size[1], askItem("1", "w1", dc.AttentionQuestion))
		if _, known := r.a.OnScreen("devbox", "2"); known {
			t.Fatal("a request that is not in the list is known")
		}
		r.openReader(t)
		r.b.items(askItem("1", "w1", dc.AttentionQuestion), askItem("2", "w2", dc.AttentionQuestion))
		r.screen(t, "the conversation of agent 1", map[string]bool{"1": true, "2": false})
		r.a.SetTab(TabInbox)
		r.screen(t, "the Inbox", map[string]bool{"1": true, "2": true})
		it := askItem("2", "w2", dc.AttentionQuestion)
		r.a.OpenItem(Row{Machine: "devbox", Item: &it})
		r.screen(t, "the sheet of request 2", map[string]bool{"1": false, "2": true})
		r.a.SetTab(TabSettings)
		r.screen(t, "Settings", map[string]bool{"1": false, "2": false})
	}
}

// TestThePaneOnTheScreenIsQuiet: a held request of the pane that the person
// looks at counts as seen, also under a dialog and under the sheet of another
// request.
func TestThePaneOnTheScreenIsQuiet(t *testing.T) {
	held := func(id, window string) dc.AttentionItem {
		it := askItem(id, window, dc.AttentionApproval)
		it.RequestID, it.Summary = "r"+id, "approve Bash: ls"
		return it
	}
	for _, kind := range []routeKind{routePane, routeTalk} {
		r := safeApp(t, 390, 844, held("1", "w1"), held("2", "w2"))
		r.a.Open(Route{Kind: kind, Machine: "devbox", Session: "web", Window: "w1", Harness: "claude-code"}, false)
		r.screen(t, "the pane", map[string]bool{"1": true, "2": false})
		r.a.offerAccess("devbox", appui.Grant{Missing: []string{"files"}})
		r.screen(t, "a dialog over the pane", map[string]bool{"1": true, "2": false})
		if !r.a.LooksAt("devbox", "web", "w1") || r.a.LooksAt("devbox", "web", "w2") || r.a.LooksAt("devbox", "", "") {
			t.Fatal("the app does not know which pane is on the screen")
		}
		r.a.ask = nil
		r.a.SetTab(TabSettings)
		r.a.stack = nil
		r.screen(t, "Settings", map[string]bool{"1": false, "2": false})
		if r.a.LooksAt("devbox", "web", "w1") {
			t.Fatal("a pane that is gone counts as on the screen")
		}
	}
}

// TestTheInboxBelowTheScreen: a request in a row below the screen is not seen.
func TestTheInboxBelowTheScreen(t *testing.T) {
	var items []dc.AttentionItem
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		it := askItem(id, "w-"+id, dc.AttentionQuestion)
		it.Since = int64(id[0])
		items = append(items, it)
	}
	r := safeApp(t, 390, 500, items...)
	r.a.SetTab(TabInbox)
	r.screen(t, "a long Inbox", map[string]bool{"a": true, "l": false})
}

// TestATapOpensTheRequest: a notification opens its live request. It waits for
// the link, and says so when the request is closed.
func TestATapOpensTheRequest(t *testing.T) {
	held := askItem("2", "w2", dc.AttentionApproval)
	held.RequestID, held.Summary = "r2", "approve Bash: ls"
	r := safeApp(t, 1280, 800, askItem("1", "w1", dc.AttentionQuestion), held)
	r.a.OpenAlert(Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "1"}})
	frames(r.tt)
	if top := r.a.top(); top == nil || top.Kind != routeTalk || top.Window != "w1" {
		t.Fatalf("a question opens %+v", top)
	}
	r.a.OpenAlert(Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "2"}})
	frames(r.tt)
	if r.a.sheet == nil || r.a.sheet.Item.RequestID != "r2" {
		t.Fatal("an approval does not open its sheet")
	}
	r.b.set(func(m *Machine) { m.Status.State, m.State = dc.TransportConnecting, appui.State{} })
	r.a.sheet = nil
	r.a.OpenAlert(Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "2"}})
	frames(r.tt)
	if !r.tt.HasText("Connecting to devbox") {
		t.Fatalf("no word about the link: %q", r.tt.Texts())
	}
	r.b.set(func(m *Machine) { m.Status.State, m.State = dc.TransportUp, appui.State{Up: true, Opened: 2, Read: 1} })
	frames(r.tt)
	if r.a.want == nil {
		t.Fatal("a list from before the link opened decides")
	}
	r.b.set(func(m *Machine) { m.State.Read = 2 })
	frames(r.tt)
	if !r.tt.HasText("This is closed. Someone answered it, or the agent went on.") || r.a.want != nil {
		t.Fatalf("no word about the closed request: %q", r.tt.Texts())
	}
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportConnecting })
	r.a.OpenAlert(Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "2"}})
	frames(r.tt)
	r.pass(wantFor + time.Second)
	if !r.tt.HasText("devbox is not connected. The request shows in the Inbox when it connects.") {
		t.Fatalf("the app waits without an end: %q", r.tt.Texts())
	}
}
