package kit

import (
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func TestTagInputAddsRefusesAndRemoves(t *testing.T) {
	f := testFrame(60, 3, token.TrueColor)
	tg := TagInput{Tags: []string{"bug"}}
	tg.Draw(f, cell.Rect{X: 1, Y: 1, W: 50, H: 1})
	typeText := func(s string) {
		for _, r := range s {
			tg.Update(ui.Event{Kind: ui.KeyEvent, Key: string(r), Text: string(r)})
		}
	}
	typeText("ui")
	if a := tg.Update(ui.Event{Kind: ui.KeyEvent, Key: "enter"}); a.Kind != ui.Change || a.Text != "bug,ui" {
		t.Fatalf("enter gave %+v", a)
	}
	typeText("bug")
	tg.Update(ui.Event{Kind: ui.KeyEvent, Key: "enter"})
	if len(tg.Tags) != 2 || tg.Message() == "" {
		t.Fatalf("a repeated tag went in: %v, message %q", tg.Tags, tg.Message())
	}
	for range 3 {
		tg.Update(ui.Event{Kind: ui.KeyEvent, Key: "backspace"})
	}
	tg.Update(ui.Event{Kind: ui.KeyEvent, Key: "backspace"})
	if tg.Update(ui.Event{Kind: ui.KeyEvent, Key: "backspace"}); len(tg.Tags) != 1 {
		t.Fatalf("two backspaces in an empty field left %v", tg.Tags)
	}
}
