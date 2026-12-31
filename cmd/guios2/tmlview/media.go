package tmlview

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"tuios.dev/tml"
	"tuios.dev/ui/imagedecode"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

const (
	imagePixels = 4096 * 4096
)

type media struct {
	busy bool
	bm   *ui.Bitmap
	w, h float32
	err  string
	dark bool
}

func (v *View) media(kind, src string) *media {
	sum := sha256.Sum256([]byte(src))
	key := kind + ":" + base64.RawStdEncoding.EncodeToString(sum[:12])
	m, ok := v.medias[key]
	if !ok {
		m = &media{}
		v.medias[key] = m
	}
	return m
}

func (v *View) decode(m *media, work func() (*ui.Bitmap, float32, float32, string)) {
	if m.busy || v.c == nil {
		return
	}
	m.busy = true
	c := v.c
	go func() {
		bm, w, h, err := work()
		c.Post(func() {
			m.busy = false
			m.bm, m.w, m.h, m.err = bm, w, h, err
			v.bump()
		})
	}()
}

func (r *draw) image(n *tml.Node, ptr string, vars map[string]any) {
	alt := r.str(n, "alt", vars)
	src := n.AttrString("src")
	payload, ok := dataImage(src)
	if !ok {
		mediaNote(alt, "")
		return
	}
	m := r.v.media("img", src)
	if m.bm == nil && m.err == "" {
		r.v.decode(m, func() (*ui.Bitmap, float32, float32, string) { return decodeImage(payload) })
	}
	switch {
	case m.err != "":
		mediaNote(alt, m.err)
	case m.bm == nil:
		ui.Box().Style(s.Width(s.Fill), s.Height(cellH*4), s.Radius(8), s.Background(track))
	default:
		el := ui.Image(m.bm).Fit(ui.Contain)
		el.Label(cmpOr(alt, "Image"))
		r.box(el.Element, n, vars, s.AlignSelf(s.Start), s.MaxWidth(m.w), s.Width(s.Fill), s.AspectRatio(m.w/m.h), s.Radius(8), s.Overflow(s.Clip))
		if acts := r.actions(n, "on-press"); len(acts) > 0 {
			el.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerRelease && ev.Button == 0 {
					r.run(acts, ptr, vars, nil)
				}
			})
		}
	}
}

func dataImage(src string) ([]byte, bool) {
	for _, t := range [...]string{"png", "jpeg", "gif", "webp"} {
		if rest, ok := strings.CutPrefix(src, "data:image/"+t+";base64,"); ok {
			b, err := base64.StdEncoding.DecodeString(rest)
			return b, err == nil
		}
	}
	return nil, false
}

func decodeImage(data []byte) (*ui.Bitmap, float32, float32, string) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, "guios cannot read this image."
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > imagePixels {
		return nil, 0, 0, "This image is too large to show."
	}
	img, _, err := imagedecode.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, "guios cannot read this image."
	}
	return ui.NewBitmap(img), float32(cfg.Width) / 2, float32(cfg.Height) / 2, ""
}

func mediaNote(alt, why string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8, 12), s.Radius(8), s.Background(track), s.AlignSelf(s.Start)).Children(func() {
		if alt != "" {
			ui.Text(alt).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3), s.Italic(true))
		}
		if why != "" {
			ui.Text(why).Style(s.FontSize(fsSmall), s.TextColor(theme.Text4))
		}
		if alt == "" && why == "" {
			ui.Text("Image").Style(s.FontSize(fsSmall), s.TextColor(theme.Text4))
		}
	})
}

func (r *draw) mermaid(n *tml.Node) {
	src := strings.TrimSpace(r.raw(n))
	ui.Column().Style(s.Gap(6), s.Width(s.Fill), s.Padding(10, 12), s.Radius(8),
		s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line)).Label("Diagram").Children(func() {
		ui.Text("Mermaid diagram").Style(s.FontSize(fsSmall), s.FontWeight(s.Semibold), s.TextColor(theme.Text3))
		ui.Text(src).Style(s.Font(r.v.o.Mono), s.FontSize(fsCode), s.TextColor(theme.Text2))
	})
}
