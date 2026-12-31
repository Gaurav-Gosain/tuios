package slot

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestShortenLeft(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"~/rillmap", 26, "~/rillmap"},
		{"~/projects/acme/internal/tiles/cache", 26, "…/tiles/cache"},
		{"~/a/very-long-single-folder-name-here", 20, "…le-folder-name-here"},
	}
	for _, tc := range cases {
		if got := shortenLeft(tc.in, tc.max); got != tc.want {
			t.Errorf("shortenLeft(%q, %d) = %q, want %q", tc.in, tc.max, got, tc.want)
		}
	}
}

func TestPaneSubtitle(t *testing.T) {
	st := store.New(nil)
	st.Apply(&proto.State{
		Viewed: "s1",
		Sessions: []proto.Session{
			{
				ID:   "s1",
				Name: "Rillmap",
				Panes: []proto.Pane{
					{ID: "p1", Title: "Shell", Process: "zsh", Shell: "zsh", Dir: "/src/rillmap", Status: proto.Idle},
					{ID: "p2", Title: "Server", Process: "sleep", Shell: "zsh", Dir: "/src/rillmap", Status: proto.Idle},
					{ID: "p3", Title: "Notes", Process: "sh", Shell: "zsh", Dir: "/src/other/deep/internal/tiles", Status: proto.Idle},
				},
				Pane:  proto.Pane{ID: "p1", Dir: "/src/rillmap"},
				Focus: "p1",
			},
		},
	})
	sess := st.Session("s1")
	check := func(id, want string) {
		t.Helper()
		p := st.Pane(id)
		var got string
		tt := ui.NewTester(func() {
			got = paneSubtitle(Pane{Pane: p, Session: sess, Store: st, Focused: ui.NewSignal(false)})
		}, 200, 100)
		tt.Close()
		if got != want {
			t.Errorf("pane %s subtitle = %q, want %q", id, got, want)
		}
	}
	check("p1", "zsh")
	check("p2", "")
	st.Pane("p2").Process.Set("python")
	check("p2", "python")
	check("p3", "…/internal/tiles")
}

type closeSpy struct {
	closed []string
}

func (c *closeSpy) Go(method string, params any, fn func(error)) {
	if method == "pane.close" {
		if p, ok := params.(proto.IDParams); ok {
			c.closed = append(c.closed, p.ID)
		}
	}
	if fn != nil {
		fn(nil)
	}
}

func TestCloseAsksOnlyWhenProgramRuns(t *testing.T) {
	spy := &closeSpy{}
	st := store.New(spy)
	st.Apply(&proto.State{
		Viewed: "s1",
		Sessions: []proto.Session{
			{
				ID:   "s1",
				Name: "Rillmap",
				Panes: []proto.Pane{
					{ID: "idle", Title: "Shell", Process: "zsh", Shell: "zsh", Dir: "~/rillmap", Status: proto.Idle},
					{ID: "busy", Title: "Tests", Process: "watch", Shell: "zsh", Dir: "~/rillmap", Status: proto.Idle},
				},
				Pane:  proto.Pane{ID: "idle", Dir: "~/rillmap"},
				Focus: "idle",
			},
		},
	})
	sess := st.Session("s1")
	if PaneRunning(st.Pane("idle")) {
		t.Fatal("idle zsh pane reported as running")
	}
	if !PaneRunning(st.Pane("busy")) {
		t.Fatal("pane running watch reported as idle")
	}

	ttIdle := ui.NewTester(func() {
		Header(Pane{Pane: st.Pane("idle"), Session: sess, Store: st, Focused: ui.NewSignal(true)})
	}, 600, 120)
	t.Cleanup(ttIdle.Close)
	ttIdle.Frame()
	if err := ttIdle.Click("Close window"); err != nil {
		t.Fatalf("click close idle: %v", err)
	}
	ttIdle.Frame()
	if len(spy.closed) != 1 || spy.closed[0] != "idle" {
		t.Fatalf("idle pane should close without asking, closed=%v", spy.closed)
	}

	if ids := sess.Panes.Peek(); len(ids) != 1 || ids[0] != "busy" {
		t.Fatalf("remaining panes = %v, want only busy", ids)
	}
	ttBusy := ui.NewTester(func() {
		Header(Pane{Pane: st.Pane("busy"), Session: sess, Store: st, Focused: ui.NewSignal(true)})
	}, 600, 300)
	t.Cleanup(ttBusy.Close)
	ttBusy.Frame()
	if _, ok := ttBusy.Find("Close window"); ok {
		t.Fatal("a single pane shows Close before hover")
	}
	if err := ttBusy.Hover("Tests"); err != nil {
		t.Fatal(err)
	}
	if err := ttBusy.Click("Close window"); err != nil {
		t.Fatalf("click close busy: %v", err)
	}
	ttBusy.MoveTo(ui.Point{X: 300, Y: 150})
	if len(spy.closed) != 1 {
		t.Fatalf("busy pane closed without asking: %v", spy.closed)
	}
	if !ttBusy.HasText("watch is running in this window.") {
		t.Fatalf("expected close confirmation dialog, got texts: %q", ttBusy.Texts())
	}
}
