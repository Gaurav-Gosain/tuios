package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestCompactStart(t *testing.T) {
	const text = "Check the login test."
	for _, d := range []device{smallPages[0].device, aPhone} {
		r := openNew(t, d, func(b *phonetest.Backend) {
			b.Talks["w20"] = appui.Page{Entries: []appui.Entry{{ID: "first", Role: "user", Kind: "text", Text: text}}, Cursor: "c1"}
		})
		r.SetPreferences(ui.Preferences{TextScale: 2})
		r.settle()
		r.write(newField, text)
		r.tap("Start")
		r.shows("Undo")
		r.settle()
		msg, ok := r.Find(text)
		undo := r.box("Undo")
		if !ok || msg.Y+msg.H+8 > undo.Y {
			t.Errorf("Message %v and Undo %v", msg, undo)
		}
		r.tap("Progress")
		r.shows("Gave it your message")
		r.back()
		r.sees("Undo")
	}
}
