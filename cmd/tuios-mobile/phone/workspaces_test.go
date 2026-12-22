package phone

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type namedBackend struct {
	tilesBackend
	names map[string]string
}

func (b *namedBackend) Windows(string, string) ([]dc.WindowRow, error) {
	return []dc.WindowRow{
		{ID: "one", Title: "one", Workspace: 1},
		{ID: "two", Title: "two", Workspace: 2},
		{ID: "three", Title: "three", Workspace: 3},
	}, nil
}

func (b *namedBackend) Call(_, verb string, _ map[string]any, out any) error {
	if verb != "session-info" {
		return errors.New("no " + verb)
	}
	raw, err := json.Marshal(map[string]any{"workspace_names": b.names})
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// TestWorkspaceTabsShowTheirNames: a workspace named on the server shows its
// name above the tiles, and one without a name its number.
func TestWorkspaceTabsShowTheirNames(t *testing.T) {
	b := &namedBackend{tilesBackend: tilesBackend{panes: map[string]*typedPane{}}, names: map[string]string{"2": "build", "3": ""}}
	a := New(b, Hooks{}, Settings{})
	a.Open(Route{Kind: routeSession, Machine: "m", Session: "s", Title: "s"}, true)
	tt := ui.NewTesterWith(a.View, 880, 700, ui.TesterOptions{Dark: true})
	for end := time.Now().Add(5 * time.Second); !tt.HasText("Workspace 1"); tt.Frame() {
		if time.Now().After(end) {
			t.Fatalf("the session shows no workspace tabs: %q", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("build") {
		t.Fatalf("the named workspace does not show its name: %q", tt.Texts())
	}
	if tt.HasText("Workspace 2") {
		t.Fatalf("the named workspace shows its number instead of its name: %q", tt.Texts())
	}
	if !tt.HasText("Workspace 3") {
		t.Fatalf("a workspace with an empty name does not show its number: %q", tt.Texts())
	}
}
