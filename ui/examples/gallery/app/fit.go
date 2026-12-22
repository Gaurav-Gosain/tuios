package app

import (
	"strconv"
	"strings"
	"sync"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

type appWrapKey struct {
	s string
	w int
}

var (
	appWrapMu    sync.Mutex
	appWrapCache = make(map[appWrapKey][]string, 64)
	smallIntText = func() [256]string {
		var a [256]string
		for i := range a {
			a[i] = strconv.Itoa(i)
		}
		return a
	}()
)

func smallInt(n int) string {
	if n >= 0 && n < len(smallIntText) {
		return smallIntText[n]
	}
	return strconv.Itoa(n)
}

func wrap(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	k := appWrapKey{s: s, w: w}
	appWrapMu.Lock()
	if cached, ok := appWrapCache[k]; ok {
		appWrapMu.Unlock()
		return cached
	}
	appWrapMu.Unlock()
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		switch {
		case line == "":
			line = word
		case ui.Width(line)+1+ui.Width(word) <= w:
			line += " " + word
		default:
			out = append(out, line)
			line = word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	appWrapMu.Lock()
	if len(appWrapCache) > 512 {
		clear(appWrapCache)
	}
	appWrapCache[k] = out
	appWrapMu.Unlock()
	return out
}

func paraRows(w int, lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(wrap(l, w))
	}
	return n
}

func para(f *ui.Frame, r cell.Rect, lines []string, slot ui.Slot) int {
	y := r.Y
	for _, l := range lines {
		for _, part := range wrap(l, r.W) {
			if y >= r.Y+r.H {
				return y - r.Y
			}
			f.TextCut(r.X, y, part, f.Style(slot, 0), r.W)
			y++
		}
	}
	return y - r.Y
}

func flowRows(w, gap int, widths []int) int {
	rows, x := 1, 0
	for i, iw := range widths {
		if i > 0 && x+gap+iw > w {
			rows++
			x = iw
			continue
		}
		if i > 0 {
			x += gap
		}
		x += iw
	}
	return rows
}

func flow(x, y, w, gap, rowGap int, widths []int, draw func(i, x, y int)) int {
	cx, rows := 0, 1
	for i, iw := range widths {
		if i > 0 && cx+gap+iw > w {
			rows++
			y += 1 + rowGap
			cx = 0
		} else if i > 0 {
			cx += gap
		}
		draw(i, x+cx, y)
		cx += iw
	}
	return rows
}

type panel struct {
	title, note string
	rows        func(w int) int
	draw        func(f *ui.Frame, r cell.Rect)
}

func (p panel) height(w int) int { return p.rows(w-4) + 4 }

func (p panel) render(f *ui.Frame, r cell.Rect) {
	prev := kit.Card(f, r, token.Surface)
	f.TextCut(r.X+2, r.Y+1, p.title, f.Style(ui.TextStrong, 0), r.W-4)
	if p.note != "" && ui.Width(p.title)+ui.Width(p.note)+6 <= r.W {
		f.TextR(r.X+r.W-2, r.Y+1, p.note, f.Style(ui.TextFaint, 0))
	}
	p.draw(f, cell.Rect{X: r.X + 2, Y: r.Y + 3, W: r.W - 4, H: r.H - 4})
	f.Restore(prev)
}

func textHints(f *ui.Frame, r cell.Rect, hs []kit.Hint, gap int) int {
	return kit.HintsAs(f, r, hs, gap+1, kit.TextKeys)
}
