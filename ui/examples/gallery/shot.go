package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tuios.dev/cell"
	"tuios.dev/shot"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

var shotTime = time.Date(2026, 12, 17, 12, 40, 0, 0, time.UTC)

func shots(dir, only string, w, h int, fontPath string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	spec := shot.FrameSpec{Frame: "none", Scale: 2}
	if data, err := os.ReadFile(fontPath); err == nil {
		spec.Font = shot.Font{Data: data}
		bold := filepath.Join(filepath.Dir(fontPath), "JetBrainsMonoNerdFontMono-Bold.ttf")
		if b, err := os.ReadFile(bold); err == nil {
			spec.BoldFont = shot.Font{Data: b}
		}
	}
	fr := shot.BuildFrame(spec, shot.FrameInputs{})
	fitted := fitAll()
	for pi, p := range pages {
		if only != "" && p.Name != only {
			continue
		}
		for ti, th := range themes {
			for di, d := range depths {
				m := newModel(w, h)
				m.page, m.theme, m.depth = pi, ti, di
				m.demos[pi] = p.New()
				f := m.host.Frame
				f.Theme = fitted[ti][di]
				for range 2 {
					f.Begin(shotTime)
					m.draw(f)
					f.End()
				}
				g := grid(f)
				if miss, _ := shot.MissingGlyphs(g, fr); len(miss) > 0 {
					fmt.Fprintf(os.Stderr, "missing glyphs in %s %s: %q\n", p.Name, th.Name, string(miss))
				}
				png, err := shot.Render(shot.FormatPNG, g, fr)
				if err != nil {
					return err
				}
				name := fmt.Sprintf("%s-%s-%s.png", p.Name, th.Name, d)
				if err := os.WriteFile(filepath.Join(dir, name), png, 0o600); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func grid(f *ui.Frame) *shot.Grid {
	t := f.Theme
	ink := t.Shown(t.Ink(token.Canvas, 0).Fg.Color)
	if t.Depth() >= token.Color16 {
		ink = t.Shown(token.ANSI(15))
		if !t.Dark() {
			ink = t.Shown(token.ANSI(0))
		}
	}
	ground := t.Shown(token.Default)
	rgb := func(c token.RGB) shot.Color { return shot.RGB(c.R, c.G, c.B) }
	g := shot.NewGrid(f.Buf.W, f.Buf.H, rgb(ink), rgb(ground))
	for y := range f.Buf.H {
		for x, c := range f.Buf.Row(y) {
			st := f.Buf.Tab.StyleOf(c.Style)
			fg, bg := ink, ground
			if st.Fg != cell.Default {
				fg = t.Shown(token.Color(st.Fg))
			}
			bgDefault := st.Bg == cell.Default
			if !bgDefault {
				bg = t.Shown(token.Color(st.Bg))
			}
			if st.Attrs&cell.Reverse != 0 {
				fg, bg = bg, fg
				bgDefault = false
			}
			sc := shot.Cell{Width: c.Width, FG: rgb(fg), BG: rgb(bg), BGDefault: bgDefault,
				Bold: st.Attrs&cell.Bold != 0, Faint: st.Attrs&cell.Faint != 0, Italic: st.Attrs&cell.Italic != 0,
				Underline: shot.Underline(st.Underline)}
			switch {
			case c.Width == 0:
			case c.Flags&cell.FlagCluster != 0:
				sc.Cluster = f.Buf.Tab.ClusterOf(c.Rune)
			case c.Rune != ' ':
				sc.Cluster = string(rune(c.Rune))
			}
			g.Cells[y][x] = sc
		}
	}
	return g
}
