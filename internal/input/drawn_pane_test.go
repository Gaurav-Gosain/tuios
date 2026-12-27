package input

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/hostinput"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func inputPair(t *testing.T) (*app.OS, *strings.Builder, *strings.Builder) {
	t.Helper()
	o, a := pasteHarness(t, false)
	o.Windows[0].ID = "a"
	o.WorkspaceFocus = make(map[int]int)
	b := new(strings.Builder)
	o.Windows = append(o.Windows, multifocusPane(t, "b", false, b))
	o.KeybindRegistry = config.NewKeybindRegistry(config.DefaultConfig())
	o.RemoteClient = true
	return o, a, b
}

func TestMousePasteTarget(t *testing.T) {
	for _, closePane := range []bool{false, true} {
		o, a, b := inputPair(t)
		o.FocusedWindow = 1
		_, _, ok := handleTerminalMouseBinding(tea.MouseClickMsg{Button: tea.MouseMiddle, X: 10, Y: 10}, o, 0)
		if !ok || o.FocusedWindow != 0 {
			t.Fatal("middle click did not request a paste into A")
		}
		o.FocusedWindow = 1
		if closePane {
			o.Windows = o.Windows[1:]
			o.FocusedWindow = 0
		}
		HandleInput(tea.ClipboardMsg{Content: "mouse", Selection: 'c'}, o)
		if b.Len() != 0 || closePane && (a.Len() != 0 || len(o.Notifications) == 0) || !closePane && a.String() != "mouse" {
			t.Fatalf("closed %t, A %q, B %q", closePane, a, b)
		}
	}
}

func TestDrawnPane(t *testing.T) {
	app.SetInputHandler(HandleInput)
	for _, change := range []string{"focus", "move", "swap", "close", "zoom", "popup", "replace"} {
		t.Run(change, func(t *testing.T) {
			o, a, b := inputPair(t)
			o.Windows[0].PTYID = "first"
			src, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			defer w.Close()
			in, err := hostinput.NewPaused(src, nil, hostinput.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			o.UseHostInput(in)
			o.FocusedWindow = 1
			switch change {
			case "move":
				o.Windows[0].Workspace = 2
			case "swap":
				o.Windows[0], o.Windows[1] = o.Windows[1], o.Windows[0]
				o.FocusedWindow = 0
			case "close":
				o.Windows = []*terminal.Window{o.Windows[1]}
				o.FocusedWindow = 0
			case "zoom":
				o.Windows[1].Zoomed = true
			case "popup":
				o.Windows[1].IsPopup = true
			case "replace":
				o.Windows[0].PTYID = "replacement"
			}
			o.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
			o.Update(tea.PasteMsg{Content: "λ"})
			want := "xλ"
			if change == "close" || change == "replace" {
				want = ""
				if len(o.Notifications) == 0 {
					t.Fatal("missing warning")
				}
			}
			if a.String() != want || b.Len() != 0 || o.GetFocusedWindow().ID != "b" {
				t.Fatalf("A %q B %q focus %s", a, b, o.GetFocusedWindow().ID)
			}
		})
	}
}

func TestOverlappingMousePastes(t *testing.T) {
	o, a, b := inputPair(t)
	for i := range 2 {
		if _, _, ok := handleTerminalMouseBinding(tea.MouseClickMsg{Button: tea.MouseMiddle, X: 10, Y: 10}, o, i); !ok {
			t.Fatal("missing request", i)
		}
	}
	for _, text := range []string{"", "first", "second", "extra"} {
		HandleInput(tea.ClipboardMsg{Content: text, Selection: 'c'}, o)
	}
	if a.String() != "first" || b.String() != "second" {
		t.Fatalf("A %q B %q", a, b)
	}
}
