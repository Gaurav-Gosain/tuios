package app

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"math"
	"sync"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
)

//go:embed media/mark.png
var markPNG []byte

//go:embed media/mark.webp
var markWebP []byte

func init() {
	register(Page{Name: "media", Order: 26, New: newMediaDemo})
}

var dunes = sync.OnceValue(func() []byte { return dunesJPEG(320, 180, false) })

var bigDunes = sync.OnceValue(func() []byte { return dunesJPEG(1920, 1080, true) })

func dunesJPEG(w, h int, detail bool) []byte {
	k := float64(w) / 320
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	lerp := func(a, b uint8, t float64) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t) }
	mix := func(a, b color.RGBA, t float64) color.RGBA {
		t = math.Max(0, math.Min(1, t))
		return color.RGBA{lerp(a.R, b.R, t), lerp(a.G, b.G, t), lerp(a.B, b.B, t), 255}
	}
	top, mid, low := color.RGBA{28, 30, 74, 255}, color.RGBA{196, 92, 120, 255}, color.RGBA{252, 186, 110, 255}
	for y := range h {
		t := float64(y) / float64(h)
		c := mix(top, mid, t*1.8)
		if t > 0.55 {
			c = mix(mid, low, (t-0.55)*4)
		}
		for x := range w {
			dx, dy := float64(x)/k-220, float64(y)/k-104
			if d := math.Hypot(dx, dy); d < 26 {
				c2 := mix(color.RGBA{255, 236, 170, 255}, c, d/30)
				img.SetRGBA(x, y, c2)
				continue
			}
			px := c
			if detail && t < 0.5 {
				if n := hash2(x, y); n%997 == 0 {
					px = mix(c, color.RGBA{255, 244, 220, 255}, 0.4+float64(n%7)/10)
				}
			}
			img.SetRGBA(x, y, px)
		}
	}
	dune := func(base, amp, freq, phase float64, c color.RGBA) {
		for x := range w {
			xs := float64(x) / k
			top := (base + amp*math.Sin(xs*freq+phase)) * k
			for y := int(top); y < h; y++ {
				if y < 0 {
					continue
				}
				depth := float64(y) - top
				shade := mix(c, color.RGBA{60, 30, 40, 255}, depth/(90*k))
				if detail {
					ripple := math.Sin(xs*0.9+depth*0.11+math.Sin(xs*0.05)*3) * math.Min(depth/(6*k), 1)
					shade = mix(shade, color.RGBA{255, 214, 160, 255}, 0.06+0.06*ripple)
				}
				img.SetRGBA(x, y, shade)
			}
		}
	}
	dune(128, 10, 0.020, 0.4, color.RGBA{214, 128, 84, 255})
	dune(146, 12, 0.014, 2.1, color.RGBA{176, 92, 70, 255})
	dune(164, 8, 0.024, 4.0, color.RGBA{120, 58, 60, 255})
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 88})
	return b.Bytes()
}

func hash2(x, y int) uint32 {
	h := uint32(x)*0x9e3779b1 ^ uint32(y)*0x85ebca6b // #nosec G115 -- a hash mixes bits.
	h ^= h >> 13
	h *= 0xc2b2ae35
	return h ^ h>>16
}

var orbit = sync.OnceValue(func() []byte {
	const cw, ch, cols, rows, frames, steps = 10, 20, 14, 7, 16, 16
	spots := [8][2]int{{6, 0}, {10, 1}, {12, 3}, {10, 5}, {6, 6}, {2, 5}, {0, 3}, {2, 1}}
	pal := color.Palette{color.RGBA{0, 0, 0, 0}}
	for s := range steps {
		lum := float64(s+1) / steps
		pal = append(pal, color.RGBA{uint8(70 + 180*lum), uint8(50 + 90*lum), uint8(140 + 115*lum), 255})
	}
	g := &gif.GIF{LoopCount: 0}
	for fi := range frames {
		img := image.NewPaletted(image.Rect(0, 0, cols*cw, rows*ch), pal)
		head := float64(fi) * float64(len(spots)) / frames
		for i, s := range spots {
			k := math.Mod(head-float64(i)+2*float64(len(spots)), float64(len(spots)))
			lum := 1 - k/float64(len(spots))
			idx := uint8(1 + int(lum*(steps-1)+0.5))
			for y := s[1] * ch; y < (s[1]+1)*ch; y++ {
				for x := s[0] * cw; x < (s[0]+2)*cw; x++ {
					img.SetColorIndex(x, y, idx)
				}
			}
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 6)
		g.Disposal = append(g.Disposal, gif.DisposalBackground)
	}
	var b bytes.Buffer
	_ = gif.EncodeAll(&b, g)
	return b.Bytes()
})

const sampleGo = `// Package wake counts the times a program wakes when it has nothing to do.
package wake

import "time"

// Idle reports whether n wakeups in d is idle: under one a minute.
func Idle(n int, d time.Duration) bool {
	if d <= 0 {
		return n == 0
	}
	perMinute := float64(n) / d.Minutes()
	return perMinute < 1 // a timer that never fires costs nothing
}
`

const sampleShell = `# Install the gallery and open it.
go install tuios.dev/ui/examples/gallery@latest
gallery -pictures auto

# Draw every page as PNG frames.
gallery -shot ./frames -w 200 -h 60
`

const sampleNotes = `**Pictures** use kitty graphics or sixel when the terminal has them.

- Block glyphs everywhere else
- An animation stops off screen
- ctrl g switches to cells`

func newMediaDemo() Demo {
	d := &formsDemo{}
	photo := &kit.Image{ID: hit.Key("gallery.photo"), Name: "photo", Data: dunes(), Alt: "Sand dunes at dusk",
		Caption: "Dunes at dusk · JPEG"}
	d.add(panel{title: "Image", note: "f fit", rows: func(int) int { return 11 },
		draw: func(f *ui.Frame, r cell.Rect) {
			photo.Caption = "Dunes at dusk · JPEG · " + photo.Fit.String()
			photo.Draw(f, r)
		}},
		photo.Update, func(on bool) { photo.Focused = on })

	viewer := &kit.ImageViewer{ID: hit.Key("gallery.viewer"), Name: "viewer", Data: bigDunes(), Alt: "Sand dunes at dusk, 1920 by 1080"}
	d.add(panel{title: "Image viewer", note: "wheel zooms · drag moves · 0 fits", rows: func(int) int { return 16 },
		draw: func(f *ui.Frame, r cell.Rect) { viewer.Draw(f, r) }},
		viewer.Update, func(on bool) { viewer.Focused = on })

	png := &kit.Image{Data: markPNG, Alt: "The tuios mark", Caption: "PNG"}
	webp := &kit.Image{Data: markWebP, Alt: "The tuios mark", Caption: "WebP"}
	cover := &kit.Image{Data: dunes(), Alt: "Sand dunes at dusk", Caption: "JPEG, cover", Fit: kit.FitCover}
	d.add(panel{title: "Formats", rows: func(int) int { return 8 },
		draw: func(f *ui.Frame, r cell.Rect) {
			w := (r.W - 2) / 3
			png.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: w, H: r.H})
			webp.Draw(f, cell.Rect{X: r.X + w + 1, Y: r.Y, W: w, H: r.H})
			cover.Draw(f, cell.Rect{X: r.X + 2*w + 2, Y: r.Y, W: w, H: r.H})
		}}, nil, nil)

	anim := &kit.Image{ID: hit.Key("gallery.anim"), Name: "orbit", Data: orbit(), Alt: "Dots that chase round a ring",
		Caption: "GIF · 16 frames · space pauses"}
	d.add(panel{title: "Animated image", note: "space pauses", rows: func(int) int { return 8 },
		draw: func(f *ui.Frame, r cell.Rect) { anim.Draw(f, r) }},
		anim.Update, func(on bool) { anim.Focused = on })

	code := &kit.Code{ID: hit.Key("gallery.code"), Name: "code", Source: sampleGo, File: "wake.go", LineNumbers: true}
	copied := ""
	d.add(panel{title: "Code block", note: "c copies, w wraps", rows: func(w int) int { return min(code.Height(w), 14) + 1 },
		draw: func(f *ui.Frame, r cell.Rect) {
			h := min(code.Height(r.W), r.H-1)
			code.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: h})
			if copied != "" {
				f.TextCut(r.X, r.Y+r.H-1, copied, f.Style(ui.TextFaint, 0), r.W)
			}
		}},
		func(ev ui.Event) ui.Action {
			a := code.Update(ev)
			if a.Kind == ui.Copy {
				copied = "Copied " + itoa(len(a.Text)) + " bytes."
			}
			return a
		}, func(on bool) { code.Focused = on })

	qr := &kit.QR{Name: "link", Text: "https://tuios.dev"}
	d.add(panel{title: "QR code", note: "tuios.dev", rows: func(int) int { return 17 },
		draw: func(f *ui.Frame, r cell.Rect) { qr.Draw(f, r) }}, nil, nil)

	broken := &kit.Image{Data: []byte("not a picture"), Alt: "A chart of the build times"}
	d.add(panel{title: "Alt text", note: "no picture", rows: func(int) int { return 3 },
		draw: func(f *ui.Frame, r cell.Rect) { broken.Draw(f, r) }}, nil, nil)
	wide := &kit.Image{Data: dunes(), Alt: "Sand dunes at dusk", Caption: "JPEG · cover fills the box", Fit: kit.FitCover}
	d.add(panel{title: "Cover", note: "crops to fill", rows: func(int) int { return 12 },
		draw: func(f *ui.Frame, r cell.Rect) { wide.Draw(f, r) }}, nil, nil)

	shell := &kit.Code{ID: hit.Key("gallery.shell"), Name: "shell", Source: sampleShell, Lang: "sh", File: "install.sh"}
	d.add(panel{title: "Shell", note: "c copies", rows: func(w int) int { return shell.Height(w) },
		draw: func(f *ui.Frame, r cell.Rect) { shell.Draw(f, r) }},
		shell.Update, func(on bool) { shell.Focused = on })

	notes := &kit.Markdown{ID: hit.Key("gallery.media.notes"), Name: "notes", Source: sampleNotes}
	d.add(panel{title: "Markdown", note: "the markdown page edits it", rows: func(int) int { return 9 },
		draw: func(f *ui.Frame, r cell.Rect) { notes.Draw(f, r) }}, notes.Update, func(on bool) { notes.Focused = on })

	actual := &kit.Image{Data: markPNG, Alt: "The tuios mark", Caption: "PNG · actual size", Fit: kit.FitActual}
	d.add(panel{title: "Actual size", rows: func(int) int { return 9 },
		draw: func(f *ui.Frame, r cell.Rect) { actual.Draw(f, r) }}, nil, nil)
	d.ring.set(0)
	return d
}
