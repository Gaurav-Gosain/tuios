package phone

import (
	"errors"
	"fmt"
	"image"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestOpaqueOverlays(t *testing.T) {
	for _, device := range []struct {
		name string
		w, h float32
	}{{"phone", 393, 852}, {"tablet", 1024, 768}} {
		for _, dark := range []bool{false, true} {
			for _, name := range []string{"New agent", "Sheet", "Sheet with reduced motion", "Confirm", "Rename", "Menu", "Conversation menu", "Hold", "Tools", "Keys", "Unsent", "Picture"} {
				t.Run(fmt.Sprintf("%s/dark=%t/%s", device.name, dark, name), func(t *testing.T) {
					checkOpaqueOverlay(t, name, device.w, device.h, dark)
				})
			}
		}
	}
}

func checkOpaqueOverlay(t *testing.T, name string, width, height float32, dark bool) {
	t.Helper()
	a := New(&talkBack{m: Machine{Name: "devbox"}}, Hooks{}, Settings{NotifyAsked: true})
	open := ui.NewSignal(false)
	tt := ui.NewTesterWith(func() {
		a.View()
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Background(s.RGB(0, 255, 0)), s.Padding(50)).Children(func() {
			choices := func() []choice { return []choice{{icon: "copy", label: "Copy", run: func() {}}} }
			switch name {
			case "Sheet", "Sheet with reduced motion":
				a.sheet(open, name, .75, func() { ui.Box().Style(s.Height(230)) })
			case "Menu":
				a.menu(name, s.Of(), choices)
			case "Conversation menu":
				a.conversationMenu(nil, s.MinHeight(48), choices)
			case "Keys":
				column(s.Height(s.Fill), s.Justify(s.End)).Children(func() {
					a.keyBar(ui.NewMemo(func() barAt { return barAt{Route{Machine: "devbox", Session: "web", Window: "w"}, true} }))
				})
			case "Unsent":
				v := paneView{a: a, p: &openPane{state: ui.NewSignal(paneHealth{late: 12})}, room: ui.Current().SafeArea(), chosen: func() bool { return true }}
				v.pendingButton(a.inMiddle())
			case "Tools":
				ui.Show(open, func() { ui.Box().Style(bubbleStyle, s.Width(200)) })
			}
		})
	}, width, height, ui.TesterOptions{Dark: dark, ReduceMotion: name == "Sheet with reduced motion"})
	defer tt.Close()
	tt.Advance(500 * time.Millisecond)
	switch name {
	case "New agent":
		a.newOpen.Set(true)
	case "Confirm":
		a.askSure(name, "Delete the folder?", "Delete", func() {})
	case "Rename":
		a.askName(name, "Save", "web", func(string) {})
	case "Menu", "Conversation menu":
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	case "Keys":
		a.term.bar.tray.Set(tray{kindKeys, "modifier:ctrl"})
	case "Unsent":
		if err := tt.Click("Your typing waits for you. Check the pane before you send."); err != nil {
			t.Fatal(err)
		}
	case "Hold":
		a.raised.Set(&lift{name: name, from: ui.Rect{X: 40, Y: 200, W: 260, H: 50}, face: func() { ui.Box().Style(s.Height(50)) }, acts: []act{{name: "Copy", icon: "copy"}}})
	case "Picture":
		a.showPicture([]bigPicture{{id: "1", name: "Test", small: func() *ui.Bitmap { return nil }, read: func() ([]byte, error) { return nil, errors.New("unavailable") }}}, "1")
	default:
		open.Set(true)
	}
	visible := false
	for i, ms := range []int{0, 16, 32, 48, 80, 300, 16, 32, 64} {
		if i == 6 {
			switch name {
			case "New agent":
				a.newOpen.Set(false)
			case "Sheet", "Sheet with reduced motion", "Tools":
				open.Set(false)
			case "Keys":
				a.shutTray()
			case "Hold":
				a.raised.Set(nil)
			default:
				tt.Key(0, ui.KeyEscape)
			}
		}
		if ms > 0 {
			tt.Advance(time.Duration(ms) * time.Millisecond)
		} else if name != "Menu" && name != "Conversation menu" && name != "Unsent" {
			tt.Frame()
		}
		if checkPanelPixels(t, tt.Image(), i) {
			visible = true
		}
	}
	if !visible {
		t.Fatal("no panel appeared")
	}
}

// A pure green page stays green under black dimming. A translucent panel
// adds red and blue but keeps the green cast. Sample flat areas inside
// each surface to exclude antialiased corners, type and the outside shadow.
func checkPanelPixels(t *testing.T, im *image.RGBA, sample int) bool {
	t.Helper()
	visible := false
	for y := 4; y < im.Rect.Dy()-4; y += 4 {
		for x := 5; x < im.Rect.Dx()-48; x += 8 {
			c := im.RGBAAt(x, y)
			if c.R < 10 || c.B < 10 || c != im.RGBAAt(x+24, y) || c != im.RGBAAt(x+48, y) || c != im.RGBAAt(x, y+4) {
				continue
			}
			if int(c.G) > int(max(c.R, c.B))+10 {
				t.Fatalf("page green shows through in sample %d at %d,%d: %v", sample, x, y, c)
			}
			visible = true
		}
	}
	return visible
}
