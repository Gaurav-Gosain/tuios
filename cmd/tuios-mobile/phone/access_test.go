//go:build mygo0

package phone

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type deniedPane struct {
	artPane
	err error
}

func (p deniedPane) Refusal() error { return p.err }

type deniedBackend struct {
	*talkBackend
	err error
}

func (b deniedBackend) OpenPane(string, string, string, func()) Pane {
	return deniedPane{artPane{termview.New(40, 12, termview.Palette{}, nil)}, b.err}
}

func (b deniedBackend) Do(string, string, map[string]any) (map[string]any, error) {
	return nil, b.err
}

func missing(right string) error {
	return &dc.VerbCallError{Code: "forbidden", Message: "refused", Hint: &dc.VerbHint{Missing: []string{right}, Table: "[hosts.tab-1]"}}
}

func deniedApp(t *testing.T, right string) (*App, *ui.Tester) {
	t.Helper()
	b, _, _ := talkApp(t, 1, 393, 852)
	a := New(deniedBackend{b, missing(right)}, Hooks{}, Settings{})
	return a, ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
}

func wants(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	all := strings.Join(tt.Texts(), "\n")
	for _, want := range texts {
		if !strings.Contains(all, want) {
			t.Fatalf("the screen does not say %q:\n%s", want, all)
		}
	}
}

// TestRefusedTypingNamesTheRight: a pane that took no typing says why, and
// shows the list to change on the machine and asks it for the right.
func TestRefusedTypingNamesTheRight(t *testing.T) {
	a, tt := deniedApp(t, "write")
	var asked []string
	answer := "open"
	a.Hooks.AskAccess = func(machine, access string) (string, error) {
		asked = append(asked, machine+" "+access)
		return answer, nil
	}
	a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}, false)
	frames(tt)
	wants(t, tt, "devbox does not let this device type in terminals or change them.")
	click(t, tt, "How to allow")
	wants(t, tt, "tuios config edit on devbox", "[hosts.tab-1]", `allow = [..., "write"]`, "tuios config apply")
	click(t, tt, "Ask devbox")
	until(t, tt, "the app does not ask", func() bool { return a.toast != "" })
	if len(asked) != 1 || asked[0] != "devbox write" {
		t.Fatalf("the app asked %q", asked)
	}
	wants(t, tt, "Choose Yes there")
}

// TestRefusedActionNamesTheRight: an action the machine refuses opens the
// sheet with the missing right.
func TestRefusedActionNamesTheRight(t *testing.T) {
	a, tt := deniedApp(t, "open")
	go a.do("devbox", "new-window", nil, "No new pane")
	until(t, tt, "the sheet does not open", func() bool { return a.ask != nil })
	frames(tt)
	wants(t, tt, "devbox does not let this device start programs.", `allow = [..., "open"]`)
	words := Refused("devbox", "write", missing("open"))
	if want := `devbox does not let this device start programs. Add "open" to allow in [hosts.tab-1] in the config of tuios on devbox. Then run tuios config apply there.`; words != want {
		t.Fatalf("the words are %q", words)
	}
	if g := appui.MissingGrant(missing("open")); len(g.Missing) != 1 {
		t.Fatalf("%+v", g)
	}
}
