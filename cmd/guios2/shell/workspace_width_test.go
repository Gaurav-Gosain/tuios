package shell

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestWorkspaceActionsFit(t *testing.T) {
	st := store.New(nil)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	data := state()
	ss := &data.Sessions[0]
	ss.Name = strings.Repeat("long name ", 12)
	ss.Workspaces = nil
	for n := 1; n <= 9; n++ {
		ss.Workspaces = append(ss.Workspaces, proto.Workspace{N: n, Panes: 1, Name: ss.Name})
	}
	st.Apply(data)
	sh := New(st, Options{StageActions: true, Workspaces: func(st *store.Store) { workspaces.Control(st, workspaces.Options{}) }})
	tt := ui.NewTester(sh.View, 640, 400)
	defer tt.Close()
	for _, w := range []float32{480, 640, 820, 1440} {
		tt.Resize(w, 400)
		tt.Frame()
		for _, label := range []string{"Split pane right", "Split pane down"} {
			r, ok := tt.Find(label)
			if !ok || r.X+r.W > w || r.W < 24 {
				t.Errorf("width %v %s %v", w, label, r)
			}
		}
	}
}
