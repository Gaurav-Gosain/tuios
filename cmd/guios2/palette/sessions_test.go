package palette

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestNewSessionsRun(t *testing.T) {
	r := setup(t)
	r.tt.Frame()
	r.reg.Run(actions.Entry{ID: "session.new"})
	p, ok := r.d.last("create")
	if c, _ := p.(proto.CreateParams); !ok || c.After != "s0" || c.Project != "devbox" || c.Worktree != "" {
		t.Fatalf("session.new sent %#v", p)
	}
	r.reg.Run(actions.Entry{ID: "session.newHome"})
	p, _ = r.d.last("create")
	if c, _ := p.(proto.CreateParams); c.Dir != proto.Home() {
		t.Fatalf("session.newHome sent %#v", p)
	}
	r.reg.Run(actions.Entry{ID: "session.newWorktree"})
	r.tt.Frame()
	if r.asker.Shown.Peek() == nil {
		t.Fatal("session.newWorktree asked for no branch")
	}
	r.tt.Type("fix/login")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	p, _ = r.d.last("create")
	if c, _ := p.(proto.CreateParams); c.Worktree != "fix/login" || c.After != "s0" {
		t.Fatalf("session.newWorktree sent %#v", p)
	}
}
