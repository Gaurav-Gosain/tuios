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
	check("p2", "4040")
	check("p3", "…/internal/tiles")
}
