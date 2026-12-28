//go:build mygo0

package phone

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func rowApp(t *testing.T, tab Tab) *ui.Tester {
	t.Helper()
	agents := []dc.Agent{{Window: "w1", Session: "infra", Name: "migrations", Harness: "codex", State: dc.AgentErrored, Message: "relation users_v2 already exists"}}
	m := Machine{Name: "studio", Status: dc.TransportStatus{State: dc.TransportUp}}
	m.State.Sessions = []dc.SessionRow{{Name: "web", Dir: "/src/web"}, {Name: "infra", Dir: "/src/infra"}}
	m.State.Agents = agents
	m.State.Inbox = appui.BuildInbox(agents, nil)
	a := New(&pairBackend{list: []Machine{m}}, Hooks{}, Settings{})
	a.SetTab(tab)
	tt := ui.NewTesterWith(a.View, 1280, 800, ui.TesterOptions{Dark: true})
	frames(tt)
	return tt
}

func beside(t *testing.T, tt *ui.Tester, text string) (color.Color, ui.Rect) {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no %q in %q", text, tt.Texts())
	}
	return tt.Image().At(int(r.X-6), int(r.Y+r.H/2)), r
}

// TestARowShowsTheFingerAndWhatIsOpen: a row changes colour under a finger,
// and the row of the open session stays marked.
func TestARowShowsTheFingerAndWhatIsOpen(t *testing.T) {
	tt := rowApp(t, TabSessions)
	calm, at := beside(t, tt, "web")
	tt.FingerDown(at.X+5, at.Y+5)
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if held, _ := beside(t, tt, "web"); held == calm {
		t.Error("a row under a finger looks the same")
	}
	tt.FingerUp(at.X+5, at.Y+5)
	frames(tt)
	if open, _ := beside(t, tt, "web"); open == calm {
		t.Error("the open session is not marked")
	}
	if other, _ := beside(t, tt, "infra"); other != calm {
		t.Error("a session that is not open is marked")
	}
}

// TestAFailedAgentSaysWhy: the sheet of an agent that failed shows the error.
func TestAFailedAgentSaysWhy(t *testing.T) {
	tt := rowApp(t, TabInbox)
	_, at := beside(t, tt, "migrations")
	tt.FingerDown(at.X+5, at.Y+5)
	tt.Frame()
	tt.Advance(900 * time.Millisecond)
	tt.Frame()
	tt.FingerUp(at.X+5, at.Y+5)
	frames(tt)
	why := strings.Count(strings.Join(tt.Texts(), " "), "users_v2 already exists")
	if !tt.HasText("migrations stopped with an error") || why != 2 {
		t.Fatalf("the error shows %d times: %q", why, tt.Texts())
	}
}
