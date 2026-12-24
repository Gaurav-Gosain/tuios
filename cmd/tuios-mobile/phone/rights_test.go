//go:build mygo0

package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

type lookBackend struct {
	*talkBackend
	t *testing.T
}

func (b lookBackend) OpenPane(string, string, string, func()) Pane {
	return deniedPane{artPane{termview.New(120, 30, termview.Palette{}, nil)}, nil}
}

func (b lookBackend) Do(_, verb string, _ map[string]any) (map[string]any, error) {
	b.t.Errorf("the app called %s without the right", verb)
	return nil, nil
}

func (b lookBackend) AskRights(string) Rights { return b.machine.Rights }

func only(rights ...string) Rights {
	may := map[string]bool{}
	for name := range grantWords {
		may[name] = false
	}
	for _, name := range rights {
		may[name] = true
	}
	return Rights{May: may, Table: "[hosts.tab-1]"}
}

func lookApp(t *testing.T, rights ...string) (*App, *ui.Tester) {
	t.Helper()
	b, _, _ := talkApp(t, 1, 393, 852)
	b.machine.Rights = only(rights...)
	a := New(lookBackend{b, t}, Hooks{}, Settings{KeyBar: KeyBarAlways})
	return a, ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
}

// TestViewOnlyPane: a pane on a computer that gives no write right says so
// before any typing, has no key bar, and a tap opens no keyboard.
func TestViewOnlyPane(t *testing.T) {
	a, tt := lookApp(t, "list", "mail")
	r := Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}
	a.Open(r, false)
	frames(tt)
	wants(t, tt, "View only. devbox does not let this device type in panes or change them.", howToAllow)
	if a.barFor(r) {
		t.Fatal("the key bar shows on a pane that takes no typing")
	}
	tt.ClickAt(180, 500)
	frames(tt)
	if on, _ := tt.TextInputActive(); on {
		t.Fatal("a tap opens the keyboard")
	}
	click(t, tt, howToAllow)
	wants(t, tt, "tuios config edit on devbox", "[hosts.tab-1]", `"write"`)
}

// TestActionsAskForTheRightFirst: an action that this device may not do opens
// the sheet with the missing right and sends nothing.
func TestActionsAskForTheRightFirst(t *testing.T) {
	r := Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}
	for name, c := range map[string]struct {
		right string
		run   func(*App)
	}{
		"new pane":       {"open", func(a *App) { a.newPane("devbox", "web") }},
		"new session":    {"open", func(a *App) { a.newSession("devbox") }},
		"rename pane":    {"write", func(a *App) { a.renamePane(r, "reader") }},
		"close pane":     {"write", func(a *App) { a.closePane(r, "reader") }},
		"rename session": {"write", func(a *App) { a.renameSession(r) }},
		"end session":    {"write", func(a *App) { a.endSession(r) }},
		"restore":        {"write", func(a *App) { a.restoreCheckpoint(r) }},
		"fit":            {"write", func(a *App) { a.fitItem(r).run() }},
	} {
		t.Run(name, func(t *testing.T) {
			a, tt := lookApp(t, "list", "mail")
			frames(tt)
			c.run(a)
			frames(tt)
			wants(t, tt, deniedTitle("devbox", []string{c.right}), `allow = [..., "`+c.right+`"]`)
		})
	}
}

// TestConversationNamesTheRight: a conversation that this device may not read
// says so, and opens by itself when the right is given.
func TestConversationNamesTheRight(t *testing.T) {
	a, tt := lookApp(t, "list", "write")
	a.openTalkOf(Route{Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}, "claude-code")
	frames(tt)
	wants(t, tt, "devbox does not let this device read conversations.", `allow = [..., "transcripts"]`)
	b := a.B.(lookBackend)
	b.machine.Rights = only("list", "write", "transcripts")
	until(t, tt, "the conversation does not open", func() bool { return tt.HasText(lineOf(1)) })
}

// TestAlertOffersOnlyWhatTheDeviceMayDo: a notification has no answer buttons
// on a computer that refuses the answers of this device.
func TestAlertOffersOnlyWhatTheDeviceMayDo(t *testing.T) {
	al := Alert{Body: "Deploy?", Actions: []AlertAction{{ID: alertAllow, Label: "Allow once"}}}
	if got := al.HeldTo("devbox", only("list", "respond")); len(got.Actions) != 1 || got.Body != "Deploy?" {
		t.Fatalf("with the right: %+v", got)
	}
	if got := al.HeldTo("devbox", Rights{}); len(got.Actions) != 1 {
		t.Fatalf("with rights that are not known: %+v", got)
	}
	if got := al.HeldTo("devbox", only("list")); len(got.Actions) != 0 || got.Body != "Deploy?\ndevbox does not let this device answer agents." {
		t.Fatalf("without the right: %+v", got)
	}
}

// TestMachineShowsItsRights: the page of a computer lists what this device
// may do there, and a right that is missing opens the line to change.
func TestMachineShowsItsRights(t *testing.T) {
	a, tt := lookApp(t, "list", "mail")
	a.Open(Route{Kind: routeMachine, Machine: "devbox"}, false)
	frames(tt)
	wants(t, tt, "What this device may do", "Read panes and agents", "Type in panes or change them", "Yes", "No")
	click(t, tt, "Start programs, No")
	wants(t, tt, "devbox does not let this device start programs.")
}

// TestRightGivenClosesTheSheet: the sheet goes away when the computer says
// that the right is there.
func TestRightGivenClosesTheSheet(t *testing.T) {
	a, tt := lookApp(t, "list")
	frames(tt)
	b := a.B.(lookBackend)
	if a.may("devbox", "write") {
		t.Fatal("the app may write")
	}
	time.Sleep(20 * time.Millisecond)
	frames(tt)
	if a.ask == nil {
		t.Fatal("the sheet closes and the right is missing")
	}
	b.machine.Rights = only("list", "write")
	a.offerAccess("devbox", a.grantOf("devbox", "write"))
	until(t, tt, "the sheet stays after the right was given", func() bool { return a.ask == nil })
	if !a.may("devbox", "write") {
		t.Fatal("the app may not write after the right was given")
	}
}
