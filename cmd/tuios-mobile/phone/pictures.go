package phone

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// picture is a picture that goes with a message. thumb is nil for data that the
// device cannot draw.
type picture struct {
	id    int
	data  []byte
	thumb *ui.Bitmap
}

const thumbSide = 72

// pickPictures asks the person for pictures and calls done on the main thread
// with have and the new ones. why is for the person.
func (a *App) pickPictures(have []picture, done func(list []picture, why string)) {
	room := maxPictures - len(have)
	if room <= 0 {
		done(have, "Remove a picture before you add another. Each message takes up to eight.")
		return
	}
	go func() {
		images, err := a.Hooks.Pick(room)
		if err != nil || len(images) > room {
			a.later(func() { done(have, "The app could not add the pictures. Try one at a time.") })
			return
		}
		next := 0
		for _, p := range have {
			next = max(next, p.id+1)
		}
		list := slices.Clone(have)
		for i, data := range images {
			thumb, _ := ui.DecodeBitmapScaled(data, thumbSide*3)
			list = append(list, picture{next + i, data, thumb})
		}
		a.later(func() { done(list, "") })
	}()
}

// pictureStrip is the row of pictures of a message that is not sent.
func (a *App) pictureStrip(list func() []picture, remove func(id int)) {
	pics := ui.NewMemoFunc(func() []picture {
		a.on()
		return slices.Clone(list())
	}, func(x, y []picture) bool {
		return slices.EqualFunc(x, y, func(p, q picture) bool { return p.id == q.id })
	})
	ui.Show(func() bool { return len(pics.Get()) > 0 }, func() {
		row(s.Wrap(true), s.Gap(10), s.Padding(4, 0, 10, 0)).Children(func() {
			ui.For(pics, func(p picture) int { return p.id }, func(p picture) {
				ui.Box().Style(s.Size(s.Px(thumbSide)), s.NoShrink(true)).Children(func() {
					if p.thumb != nil {
						ui.Image(p.thumb).Fit(ui.Cover).Label("Picture").Style(s.Size(s.Px(thumbSide)), s.Radius(14), s.BorderWidth(1), s.BorderColor(tone.Line2))
					} else {
						ui.Box().Style(s.Size(s.Px(thumbSide)), s.Radius(14), s.Background(tone.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							Icon("image", 22, tone.Text3)
						})
					}
					tap("Remove the picture", func() { remove(p.id) }).Style(s.Position(s.Absolute), s.Top(-8), s.Right(-8), s.Size(s.Px(touch)), s.Radius(22), s.Align(s.Center), s.Justify(s.Center), s.Pressed(s.Background(s.Transparent))).Children(func() {
						ui.Box().Style(s.Size(s.Px(24)), s.Radius(12), s.Background(tone.Sheet), s.BorderWidth(1), s.BorderColor(tone.Line2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							Icon("x", 14, tone.Text)
						})
					})
				})
			})
		})
	})
}

// dictate hears the person and gives the words to done on the main thread.
func (a *App) dictate(done func(words string)) {
	go func() {
		words, err := a.Hooks.Dictate()
		if err != nil {
			words = ""
		}
		a.later(func() { done(words) })
	}()
}
