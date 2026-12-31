package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestWorkingInset(t *testing.T) {
	r := openNew(t, smallPages[0].device, func(b *phonetest.Backend) {
		b.Talks["w20"] = appui.Page{Entries: []appui.Entry{{ID: "first", Kind: "text", Role: "user", Text: "Check the login test."}}, Cursor: "c1"}
	})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.write(newField, "Check the login test.")
	r.tap("Start")
	r.shows("Undo")
	r.settle()
	b, ok := r.Find("Working")
	if !ok {
		t.Fatal("The work row is missing.")
	}
	img := r.Image()
	scale := float32(img.Bounds().Dx()) / 360
	x, y := int(300*scale), int(b.Center().Y*scale)
	if img.At(x, y) != img.At(x, y-int(23*scale)) || img.At(x, y) != img.At(x, y+int(23*scale)) {
		t.Errorf("The work row has no inset at %v", b)
	}
}
