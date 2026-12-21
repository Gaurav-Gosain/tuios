package kit_test

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

// An ImageViewer in a 40 by 15 cell box. The wheel zooms around the
// pointer, 1 shows the picture at its own size and 0 fits it again. Send
// the viewer every event and draw it every frame: it asks the frame for the
// next one while a zoom moves.
func ExampleImageViewer() {
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#16161e"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#7aa2f7")})
	f := ui.NewFrame(60, 20, th.Fit(token.TrueColor))
	f.CellW, f.CellH = 10, 20

	photo := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	for y := range 900 {
		for x := range 1600 {
			photo.Set(x, y, color.RGBA{uint8(x / 7), uint8(y / 4), 160, 255})
		}
	}
	v := &kit.ImageViewer{ID: hit.Key("photo"), Name: "photo", Picture: photo, Alt: "A gradient", Focused: true}
	box := cell.Rect{W: 40, H: 15}
	now := time.Unix(0, 0)
	draw := func() {
		now = now.Add(time.Second)
		f.Begin(now)
		v.Draw(f, box)
		f.End()
	}

	draw()
	fmt.Println(v.Readout())
	v.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 10, Y: 5, Button: ui.WheelUp, Action: ui.Wheel}})
	draw()
	fmt.Println(v.Readout())
	v.Update(ui.Key("1"))
	draw()
	fmt.Println(v.Readout())
	v.Update(ui.Key("0"))
	draw()
	fmt.Println(v.Readout())
	// Output:
	// Fit 25%
	// 31%
	// 1:1
	// Fit 25%
}
