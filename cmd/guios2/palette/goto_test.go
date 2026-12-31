package palette

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func (r *rig) gotoOpen(t *testing.T, id string) {
	t.Helper()
	r.reg.Run(actions.Entry{ID: id})
	r.tt.Frame()
	if !r.gt.Open.Peek() {
		t.Fatalf("%s did not open the goto picker", id)
	}
}

func TestGotoGroupsAndSkipsWhereYouAre(t *testing.T) {
	r := setup(t)
	r.gotoOpen(t, "goto_picker")
	for _, want := range []string{"Agents", "Sessions", "auth refresh", "session 4", "12"} {
		if !r.tt.HasText(want) {
			t.Errorf("no %q in %q", want, r.tt.Texts())
		}
	}
	want := []string{"Agents 1", "Sessions 12", "Workspaces 24", "Panes 12"}
	if heads := r.heads(); !slices.Equal(heads, want) {
		t.Errorf("headings %q, want %q", heads, want)
	}
	if got := r.gt.Chosen.Peek(); got != "s:s1" {
		t.Errorf("chosen %q, want s:s1: the agent and session 0 are where the user is", got)
	}
}

func (r *rig) heads() []string {
	var heads []string
	for _, row := range r.gt.spec.rank(r.gt.spec.items(), r.gt.Query.Peek()) {
		if row.it == nil {
			heads = append(heads, fmt.Sprintf("%s %d", row.head, row.count))
		}
	}
	return heads
}

func TestGotoSigils(t *testing.T) {
	r := setup(t)
	r.gotoOpen(t, "prefix_session_switcher")
	if h := r.heads(); !slices.Equal(h, []string{"Sessions 12"}) {
		t.Fatalf("# keeps %q", h)
	}
	r.gt.Open.Set(false)
	r.tt.Frame()
	r.gotoOpen(t, "prefix_workspace_switcher")
	if h := r.heads(); !slices.Equal(h, []string{"Workspaces 24"}) {
		t.Fatalf("! keeps %q", h)
	}
}

func TestGotoWorkspaceShowsIt(t *testing.T) {
	r := setup(t)
	r.gotoOpen(t, "prefix_workspace_switcher")
	r.tt.Type("session 3")
	r.tt.Frame()
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if r.gt.Open.Peek() {
		t.Fatal("Enter left the picker open")
	}
	if got := r.st.Selected.Peek(); got != "s3" {
		t.Fatalf("selected %q, want s3", got)
	}
	p, ok := r.d.last("workspace")
	if w, _ := p.(proto.WorkspaceParams); !ok || w.Session != "s3" || w.Workspace != 2 {
		t.Fatalf("workspace sent %#v", p)
	}
}

func TestGotoAgentFocusesThePane(t *testing.T) {
	r := setup(t)
	r.st.Select("s5")
	r.gotoOpen(t, "goto_picker")
	r.tt.Type("@auth")
	r.tt.Frame()
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	p, ok := r.d.last("focus")
	if f, _ := p.(proto.FocusParams); !ok || f.Session != "s0" || f.Pane != "a" {
		t.Fatalf("focus sent %#v", p)
	}
	if got := r.st.Selected.Peek(); got != "s0" {
		t.Fatalf("selected %q, want s0", got)
	}
}

func TestGotoRenameAndCloseTwice(t *testing.T) {
	r := setup(t)
	r.gotoOpen(t, "prefix_session_switcher")
	r.tt.Type("session 7")
	r.tt.Frame()
	r.tt.Key(ui.Ctrl, ui.KeyD)
	r.tt.Frame()
	if !r.tt.HasText("again to close") {
		t.Fatalf("the first Ctrl+D asks nothing: %q", r.tt.Texts())
	}
	if _, ok := r.d.last("close"); ok {
		t.Fatal("the first Ctrl+D closed the session")
	}
	r.tt.Key(ui.Ctrl, ui.KeyD)
	r.tt.Frame()
	p, ok := r.d.last("close")
	if c, _ := p.(proto.CloseParams); !ok || c.ID != "s7" {
		t.Fatalf("close sent %#v", p)
	}

	r.tt.Key(ui.Ctrl, ui.KeyR)
	r.tt.Frame()
	if r.gt.Open.Peek() || r.asker.Shown.Peek() == nil {
		t.Fatal("Ctrl+R did not ask for a name")
	}
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Type("api")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	p, ok = r.d.last("rename")
	if n, _ := p.(proto.RenameParams); !ok || n.ID != "s7" || n.Name != "api" {
		t.Fatalf("rename sent %#v", p)
	}
}

func TestGotoMakesASession(t *testing.T) {
	r := setup(t)
	r.gotoOpen(t, "prefix_session_switcher")
	r.tt.Type("scratch")
	r.tt.Frame()
	if !r.tt.HasText("No session has the name scratch. Enter makes it.") {
		t.Fatalf("no offer to make the session: %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	p, ok := r.d.last("create")
	c, _ := p.(proto.CreateParams)
	if !ok || c.Name != "scratch" || c.After != "s0" || c.Project != "devbox" {
		t.Fatalf("create sent %#v", p)
	}
	st := state()
	st.Sessions = append(st.Sessions, proto.Session{ID: "s12", Name: "scratch", Project: "devbox",
		Panes: []proto.Pane{{ID: "n", Process: "zsh"}}})
	r.st.Apply(st)
	r.tt.Frame()
	if got := r.st.Selected.Peek(); got != "s12" {
		t.Fatalf("selected %q, want the new session", got)
	}
}

// TestGotoFrame writes 2x frames of the goto picker to $GUIOS2_FRAMES.
func TestGotoFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		r := setup(t)
		r.tt.SetScale(2)
		r.tt.SetDark(dark)
		r.gotoOpen(t, "goto_picker")
		r.tt.Advance(300 * time.Millisecond)
		r.tt.Frame()
		name := "goto-light.png"
		if dark {
			name = "goto-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, r.tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
