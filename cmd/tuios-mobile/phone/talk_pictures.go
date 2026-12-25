package phone

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	talkPicturesKept = 24
	talkPictureSide  = 1600
	talkPictureHigh  = 220
	talkPictureWide  = 320
	talkPictureOpen  = 640
)

// talkPicture is a picture of a conversation, which the app reads from the
// machine when its row shows.
type talkPicture struct {
	key    string
	bitmap *ui.Bitmap
	busy   bool
	failed bool
}

// talkPictures are the pictures used last, the newest at the end.
type talkPictures []*talkPicture

func (p *talkPictures) of(key string) *talkPicture {
	i := slices.IndexFunc(*p, func(x *talkPicture) bool { return x.key == key })
	x := &talkPicture{key: key}
	if i >= 0 {
		x = (*p)[i]
		*p = slices.Delete(*p, i, i+1)
	} else if len(*p) >= talkPicturesKept {
		*p = slices.Delete(*p, 0, 1)
	}
	*p = append(*p, x)
	return x
}

func (a *App) loadTalkPicture(t *talk, p *talkPicture, id string) {
	if p.bitmap != nil || p.failed || p.busy {
		return
	}
	p.busy = true
	r := t.r
	fetch(a, r.Machine, func() (*ui.Bitmap, error) {
		data, err := a.B.TranscriptImage(r.Machine, r.Session, r.Window, id)
		if err != nil {
			return nil, err
		}
		return ui.DecodeBitmapScaled(data, talkPictureSide)
	}, func(bm *ui.Bitmap, err error) {
		if t.list != nil {
			t.list.HoldPlace()
		}
		p.busy, p.bitmap, p.failed = false, bm, err != nil
	})
}

func pictureFit(w, h, wide, high float32) (float32, float32) {
	k := min(1, wide/w, high/h)
	return max(48, w*k), max(48, h*k)
}

type pictureFace struct {
	bitmap       *ui.Bitmap
	open, failed bool
	w, h         float32
}

// talkPicture shows a picture small. A touch makes it larger.
func (a *App) talkPicture(t *talk, e appui.Entry, room func() float32) {
	p := a.pictures.of(t.r.key() + "\x00" + e.ID)
	key := "picture-" + e.ID
	a.eachLink(t.r.Machine, func() {
		if p.failed {
			a.change(func() { p.failed = false })
		}
	})
	ui.Watch(func() bool { a.on(); return a.isUp(t.r.Machine) && !p.failed && p.bitmap == nil }, func(on, _ bool) {
		if on {
			a.loadTalkPicture(t, p, e.ID)
		}
	})
	ui.DynamicOn(func() pictureFace {
		a.on()
		f := pictureFace{bitmap: p.bitmap, open: t.open[key], failed: p.failed}
		if p.failed {
			return f
		}
		w, h := float32(200), float32(120)
		if im := e.Image; im != nil && im.Width > 0 && im.Height > 0 {
			w, h = float32(im.Width), float32(im.Height)
		}
		if p.bitmap != nil {
			bw, bh := p.bitmap.Size()
			w, h = float32(bw), float32(bh)
		}
		wide, high := float32(talkPictureWide), float32(talkPictureHigh)
		if f.open {
			wide, high = talkWidth, talkPictureOpen
		}
		f.w, f.h = pictureFit(w, h, min(wide, room()), high)
		return f
	}, func(f pictureFace) {
		if f.failed {
			button("Load the picture again", lookQuiet, func() { a.change(func() { p.failed = false }) })
			return
		}
		label := "Picture. Open"
		if f.open {
			label = "Picture. Close"
		}
		tap(label, func() { a.unfold(t, key) }).Style(s.Width(f.w), s.Height(f.h), s.Radius(14), s.Overflow(s.Clip), s.Background(tone.Well), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if f.bitmap != nil {
				ui.Image(f.bitmap).Fit(ui.Contain).Style(s.Width(f.w), s.Height(f.h))
				return
			}
			Icon("image", 20, tone.Text3)
		})
	})
}

// toolPictures are the pictures that the tools of a block gave back.
func (a *App) toolPictures(t *talk, images []appui.Entry, end bool) {
	if len(images) == 0 {
		return
	}
	room := ui.NewSignal(float32(talkPictureWide))
	side := s.Start
	if end {
		side = s.End
	}
	box := row(s.Wrap(true), s.Align(s.Start), s.Justify(side), s.Gap(8), s.PaddingTop(8))
	box.Children(func() {
		for _, e := range images {
			a.talkPicture(t, e, room.Get)
		}
	})
	size := box.Size()
	ui.Watch(func() float32 { return size.Get().Width }, func(w, _ float32) {
		if w > 0 {
			room.Set(w)
		}
	})
}
