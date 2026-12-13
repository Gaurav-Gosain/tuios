package look

import (
	"bytes"
	"image/gif"
	"io"
	"os"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

const (
	imagePx   = 4096
	gifMemMax = 256 << 20
	svgMax    = 8 << 20
)

type imageView struct {
	ready  *ui.Signal[bool]
	src    *ui.Signal[ui.ImageSource]
	err    *ui.Signal[string]
	scale  *ui.Signal[float32]
	player *ui.VideoPlayer
	frames int
	w, h   int
	box    ui.Element
	scroll *ui.ScrollState
}

func (im *imageView) close() {
	if im.player != nil {
		im.player.Close()
	}
}

func (im *imageView) meta() []string {
	if !im.ready.Get() || im.w == 0 {
		return nil
	}
	out := []string{strconv.Itoa(im.w) + " × " + strconv.Itoa(im.h)}
	if im.frames > 1 {
		out = append(out, strconv.Itoa(im.frames)+" frames")
	}
	if sc := im.scale.Get(); sc > 0 {
		out = append(out, strconv.Itoa(int(sc*100+0.5))+"%")
	}
	return out
}

func (l *Look) image() *imageView {
	if l.img != nil {
		return l.img
	}
	im := &imageView{ready: ui.NewSignal(false), src: ui.NewSignal[ui.ImageSource](nil), err: ui.NewSignal(""), scale: ui.NewSignal[float32](0)}
	l.img = im
	c, ctx, path, svg := ui.Current(), l.ctx, l.Path, l.kind == preview.SVG
	go func() {
		if svg {
			var pic *ui.SVG
			data, err := readCapped(path, svgMax)
			if err == nil {
				pic, err = ui.ParseSVG(data)
			}
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					im.err.Set("guios cannot draw this SVG. Its source is in the Source view.")
					return
				}
				w, h := pic.Size()
				im.w, im.h = max(int(w+0.5), 1), max(int(h+0.5), 1)
				im.src.Set(pic)
				im.ready.Set(true)
			})
			return
		}
		pic, err := preview.DecodeImage(ctx, path, imagePx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.Post(func() { im.err.Set(ErrText(err)) })
			return
		}
		var dec ui.VideoDecoder
		frames := 1
		if pic.Format == "gif" {
			if g, err := gif.DecodeAll(bytes.NewReader(pic.Data)); err == nil && len(g.Image) > 1 &&
				int64(g.Config.Width)*int64(g.Config.Height)*int64(len(g.Image)) <= gifMemMax {
				frames = len(g.Image)
				if d, err := ui.NewGIFDecoder(pic.Data); err == nil {
					dec = d
				}
			}
		}
		var bm *ui.Bitmap
		if dec == nil {
			if pic.Data != nil {
				bm, err = ui.DecodeBitmap(pic.Data)
			} else {
				bm = ui.NewBitmap(pic.Img)
			}
			if err != nil {
				c.Post(func() { im.err.Set("The picture could not be read.") })
				return
			}
		}
		c.Post(func() {
			if ctx.Err() != nil {
				if cl, ok := dec.(io.Closer); ok {
					_ = cl.Close()
				}
				return
			}
			var player *ui.VideoPlayer
			if dec != nil {
				if p, err := ui.NewVideoPlayer(dec); err == nil {
					player = p.SetLoop(true)
				} else if bm, err = ui.DecodeBitmap(pic.Data); err != nil {
					im.err.Set("The picture could not be read.")
					return
				}
			}
			im.player, im.frames, im.w, im.h = player, frames, pic.W, pic.H
			if bm != nil {
				im.src.Set(bm)
			}
			im.ready.Set(true)
		})
	}()
	return im
}

func readCapped(path string, limit int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > limit {
		return nil, preview.ErrTooLarge
	}
	return os.ReadFile(path)
}

type imageState int

const (
	imageLoading imageState = iota
	imageFailed
	imageReady
)

func (im *imageView) state() imageState {
	switch {
	case im.err.Get() != "":
		return imageFailed
	case im.ready.Get():
		return imageReady
	}
	return imageLoading
}

func (l *Look) imageBody() {
	im := l.image()
	ui.DynamicOn(im.state, func(st imageState) {
		switch st {
		case imageLoading:
			if l.waited.Peek() {
				waiting(l.Name)
			}
		case imageFailed:
			Failed(im.err.Peek())
		default:
			im.view()
		}
	})
}

func (im *imageView) view() {
	fit := func() bool { return im.scale.Get() == 0 }
	im.scroll = ui.NewScrollState()
	im.box = ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0),
		s.Overflow(func() s.OverflowMode {
			if fit() {
				return s.Clip
			}
			return s.ScrollBoth
		}))
	im.box.Label("Picture").TrackScroll(im.scroll).Children(func() {
		gap := func() { ui.Box().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)) }
		ui.Column().Style(
			s.Position(func() s.PositionMode {
				if fit() {
					return s.Absolute
				}
				return s.Relative
			}),
			s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
			s.MinWidth(s.Fill), s.MinHeight(s.Fill), s.Padding(16),
		).Children(func() {
			gap()
			ui.Row().Style(s.NoShrink(true), s.Align(s.Center),
				s.Grow(func() float32 {
					if fit() {
						return 1
					}
					return 0
				}),
				s.MinHeight(0),
			).Children(func() {
				gap()
				var el *ui.ImageElement
				if im.player != nil {
					el = ui.Video(im.player)
				} else {
					el = ui.Image(im.src)
				}
				el.Label("Picture")
				el.Fit(ui.Contain)
				el.Style(
					s.NoShrink(true),
					s.MaxWidth(func() s.Length {
						if fit() {
							return s.Px(float32(im.w))
						}
						return s.Auto
					}),
					s.MaxHeight(func() s.Length {
						if fit() {
							return s.Px(float32(im.h))
						}
						return s.Auto
					}),
					s.Width(func() s.Length {
						if sc := im.scale.Get(); sc > 0 {
							return s.Px(float32(im.w) * sc)
						}
						return s.Fill
					}),
					s.Height(func() s.Length {
						if sc := im.scale.Get(); sc > 0 {
							return s.Px(float32(im.h) * sc)
						}
						return s.Fill
					}),
				)
				gap()
			})
			gap()
		})
	})
}

func (im *imageView) fit() float32 {
	if im.w == 0 || im.h == 0 || im.box == (ui.Element{}) {
		return 1
	}
	b := im.box.Bounds()
	if b.W <= 32 || b.H <= 32 {
		return 1
	}
	return min((b.W-32)/float32(im.w), (b.H-32)/float32(im.h), 1)
}

func (im *imageView) zoom(k float32) {
	if k == 0 {
		im.scale.Set(0)
		return
	}
	old := im.scale.Peek()
	if old == 0 {
		old = im.fit()
	}
	sc := min(max(old*k, 0.05), 32)
	im.scale.Set(sc)
	if im.box == (ui.Element{}) || im.scroll == nil {
		return
	}
	b := im.box.Bounds()
	keep := func(at, view float32, size int) float32 {
		was, now := float32(size)*old+32, float32(size)*sc+32
		if now <= view {
			return 0
		}
		f := (at + min(view, was)/2) / was
		return max(f*now-view/2, 0)
	}
	im.scroll.ScrollTo(keep(im.scroll.X(), b.W, im.w), keep(im.scroll.Y(), b.H, im.h))
}

func (im *imageView) togglePlay() {
	if im.player == nil {
		return
	}
	if im.player.Playing() {
		im.player.Pause()
	} else {
		im.player.Play()
	}
}
