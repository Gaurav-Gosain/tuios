package phone

import (
	"path"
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
)

// talkPicture is a picture of a conversation, which the app reads from the
// machine when its row shows.
type talkPicture struct {
	key    string
	bitmap *ui.Bitmap
	busy   bool
	failed bool
	gone   bool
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
		p.busy, p.bitmap, p.failed, p.gone = false, bm, err != nil, pictureGone(err)
	})
}

func pictureFit(w, h, wide, high float32) (float32, float32) {
	k := min(1, wide/w, high/h)
	return max(48, w*k), max(48, h*k)
}

type pictureFace struct {
	bitmap       *ui.Bitmap
	failed, gone bool
	w, h         float32
}

// talkPicture shows a picture small. A touch fills the window with it.
func (a *App) talkPicture(t *talk, e appui.Entry, room func() float32) {
	p := a.pictures.of(t.r.key() + "\x00" + e.ID)
	id := t.pictureID(e.ID)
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
		f := pictureFace{bitmap: p.bitmap, failed: p.failed, gone: p.gone}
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
		f.w, f.h = pictureFit(w, h, min(talkPictureWide, room()), talkPictureHigh)
		return f
	}, func(f pictureFace) {
		if f.gone {
			txt("This picture is gone.", font.Line, tone.Text3)
			return
		}
		if f.failed {
			button("Load the picture again", lookQuiet, func() { a.change(func() { p.failed = false }) }).Style(s.MaxWidth(s.Percent(100)))
			return
		}
		a.inPlace(id, tap("Picture. Open", func() { a.showPicture(a.talkPicturesOf(t), id) })).Style(s.Width(f.w), s.Height(f.h), s.Radius(14), s.Overflow(s.Clip), s.Background(tone.Well), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if f.bitmap != nil {
				ui.Image(f.bitmap).Fit(ui.Contain).Style(s.Width(f.w), s.Height(f.h))
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Radius(14), s.BorderWidth(1), s.BorderColor(tone.Line2))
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

func (t *talk) pictureID(entry string) string { return t.r.key() + "\x00" + entry }

// talkPicturesOf are all pictures of a conversation, in its order.
func (a *App) talkPicturesOf(t *talk) []bigPicture {
	names := map[string]string{}
	var out []bigPicture
	for i := range t.conv.Entries {
		e := &t.conv.Entries[i]
		if e.Image == nil {
			if e.ToolID != "" && isPicture(e.Target) {
				names[e.ToolID] = path.Base(e.Target)
			}
			continue
		}
		id, r := e.ID, t.r
		p := bigPicture{id: t.pictureID(id), name: "Picture", machine: r.Machine, width: float32(e.Image.Width), height: float32(e.Image.Height)}
		if name := names[e.ToolID]; e.ToolID != "" && name != "" {
			p.name = name
		}
		p.read = func() ([]byte, error) { return a.B.TranscriptImage(r.Machine, r.Session, r.Window, id) }
		p.small = func() *ui.Bitmap {
			a.on()
			if i := slices.IndexFunc(a.pictures, func(x *talkPicture) bool { return x.key == p.id }); i >= 0 {
				return a.pictures[i].bitmap
			}
			return nil
		}
		out = append(out, p)
	}
	return out
}

func isPicture(name string) bool {
	return ends(name, pictureEnds) || ends(name, []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp"})
}
