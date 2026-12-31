package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestSearchInset(t *testing.T) {
	r := serverPhone(t)
	r.Resize(360, 640)
	r.SetInsets(24, 0, 16, 0)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.Key(ui.Ctrl|ui.Shift, ui.KeyF)
	r.settle()
	r.Type("server")
	r.settle()
	r.tap("Previous match")
	b := r.box("Copy match")
	img := r.Image()
	scale := float32(img.Bounds().Dx()) / 360
	x, y := int((b.X+1)*scale), int((b.Y+b.H+4)*scale)
	if img.At(x, y) != img.At(x, int((b.Y+4)*scale)) {
		t.Errorf("The result row has less than four points below it at %v", b)
	}
}
