//go:build mygo0

package phone

import (
	"slices"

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

type talkPicture struct {
	key    string
	bitmap *ui.Bitmap
	busy   bool
	failed bool
}

type talkPictures struct {
	all  []*talkPicture
	busy bool
}

func (p *talkPictures) of(key string) *talkPicture {
	i := slices.IndexFunc(p.all, func(x *talkPicture) bool { return x.key == key })
	if i >= 0 {
		x := p.all[i]
		p.all = append(slices.Delete(p.all, i, i+1), x)
		return x
	}
	x := &talkPicture{key: key}
	if len(p.all) >= talkPicturesKept {
		p.all = slices.Delete(p.all, 0, 1)
	}
	p.all = append(p.all, x)
	return x
}

func (a *App) loadTalkPicture(t *talk, p *talkPicture, id string) {
	if p.bitmap != nil || p.failed || a.pictures.busy || !a.connected(t.r.Machine) {
		return
	}
	p.busy, a.pictures.busy = true, true
	r := t.r
	go func() {
		var bm *ui.Bitmap
		data, err := a.B.TranscriptImage(r.Machine, r.Session, r.Window, id)
		if err == nil {
			bm, err = ui.DecodeBitmapScaled(data, talkPictureSide)
		}
		a.pending <- func() {
			p.busy, a.pictures.busy = false, false
			p.bitmap, p.failed = bm, err != nil
			t.list.HoldPlace()
		}
		a.redraw()
	}()
}

func pictureFit(w, h, wide, high float32) (float32, float32) {
	k := min(1, wide/w, high/h)
	return max(48, w*k), max(48, h*k)
}

func (a *App) talkPicture(c *ui.Context, s *Style, t *talk, e appui.Entry, room float32) {
	if room <= 0 {
		room = talkPictureWide
	}
	p := a.pictures.of(t.r.key() + "\x00" + e.ID)
	a.loadTalkPicture(t, p, e.ID)
	key := "picture-" + e.ID
	w, h := float32(200), float32(120)
	if im := e.Image; im != nil && im.Width > 0 && im.Height > 0 {
		w, h = float32(im.Width), float32(im.Height)
	}
	if p.bitmap != nil {
		bw, bh := p.bitmap.Size()
		w, h = float32(bw), float32(bh)
	}
	wide, high := float32(talkPictureWide), float32(talkPictureHigh)
	label := "Picture. Open"
	if t.open[key] {
		wide, high, label = talkWidth, talkPictureOpen, "Picture. Close"
	}
	w, h = pictureFit(w, h, min(wide, room), high)
	if p.failed {
		w, h, label = min(248, room), 48, "Load the picture again"
	}
	box := ui.ButtonBase(c.Key(key)).Size(w, h).Radius(14).Clip().Background(s.Well).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).Label(label)
	box.Children(func() {
		switch {
		case p.bitmap != nil:
			ui.Image(c, p.bitmap).Size(w, h).Fit(ui.Contain)
		case p.failed:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				Icon(c, "image-off", 18, s.Text2).Shrink(0)
				s.Txt(c, "No picture. Tap to try again.", s.Type.Meta, s.Text2).SingleLine()
			})
		default:
			Icon(c, "image", 20, s.Text3)
		}
	})
	if !box.Clicked() {
		return
	}
	if p.failed {
		p.failed = false
		return
	}
	a.unfold(t, key)
}

func (a *App) toolPictures(c *ui.Context, s *Style, t *talk, images []appui.Entry) {
	if len(images) == 0 {
		return
	}
	row := ui.Row(c.Key("pictures")).Wrap().AlignItems(ui.Start).Gap(8).MarginTop(8)
	row.Children(func() {
		for _, e := range images {
			a.talkPicture(c, s, t, e, row.LayoutBounds().W)
		}
	})
}
