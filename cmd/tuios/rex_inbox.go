package main

import (
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui/hit"
)

func (v *rexInbox) text(x, y, width int, s string, style uint16) int {
	b := v.frame.Buf
	if y < 0 || y >= b.H || x >= b.W {
		return 0
	}
	return v.frame.TextCut(x, y, s, style, min(b.W-x, width))
}

func (v *rexInbox) region(x, y, width, height int, kind hit.Kind, index int) {
	v.frame.Hits.Add(hit.Region{Rect: cell.Rect{X: x, Y: y, W: width, H: height}, Kind: kind, Index: index})
}

func (v *rexInbox) hint(x, y, i int, key, label string) int {
	w := v.text(x, y, 12, key, v.accent)
	w += v.text(x+w, y, 13, label, v.dim)
	v.region(x, y, w, 1, hit.Area, i)
	return x + w + 2
}

func (v *rexInbox) draw() {
	if v.stream == nil {
		return
	}
	f := v.frame
	f.Begin(time.Time{})
	f.Buf.Clear()
	w, h := f.Buf.W, f.Buf.H
	v.bold = f.Buf.Tab.Style(cell.Style{Attrs: cell.Bold})
	v.dim = f.Buf.Tab.Style(cell.Style{Attrs: cell.Faint})
	v.accent = f.Buf.Tab.Style(cell.Style{Fg: cell.ANSI(4), Attrs: cell.Bold})
	v.active = f.Buf.Tab.Style(cell.Style{Fg: cell.ANSI(4), Attrs: cell.Bold | cell.Reverse})
	if w < 28 || h < 14 {
		v.text(1, 0, w-1, "Enlarge the Inbox.", v.bold)
	} else {
		v.layout(w, h)
	}
	v.output = v.encoder.Encode(v.output, f.Buf, cell.Cursor{})
	if len(v.output) != 0 {
		_, _ = v.stream.Write(v.output)
		v.output = v.output[:0]
	}
}

func (v *rexInbox) layout(w, h int) {
	n := len(v.items)
	v.text(2, 1, 6, "tuios", v.accent)
	v.text(9, 1, 7, "Inbox", v.bold)
	count := strconv.Itoa(n) + " waiting"
	v.text(w-2-len(count), 1, len(count), count, v.dim)
	rule := strings.Repeat("─", w-4)
	v.text(2, 2, w-4, rule, v.dim)
	v.text(2, h-3, w-4, rule, v.dim)
	v.hint(w-11, h-2, 5, "r", " Refresh")
	x := 2
	if n == 0 {
		v.text(2, h/2-1, w-4, "No questions yet", v.bold)
		v.text(2, h/2+1, w-4, "Waiting agents appear here.", v.dim)
	} else {
		a, b := "", ""
		if w >= 66 {
			a = " Question"
			b = " Answer"
		}
		pos := v.hint(2, h-2, 1, "↑", "")
		pos = v.hint(pos, h-2, 0, "↓", a)
		pos = v.hint(pos, h-2, 3, "←", "")
		pos = v.hint(pos, h-2, 2, "→", b)
		if w >= 40 {
			v.hint(pos, h-2, 4, "Enter", " Review")
		}
		if w >= 84 {
			x = v.list(w/3, h)
		}
		v.detail(x, w-x-2, h)
	}
	notice := v.note
	if v.problem != "" {
		notice = v.problem
	}
	if v.pending != nil {
		notice = "Confirm in the Rex app."
	}
	v.text(x, h-4, w-x-2, notice, v.accent)
}

func (v *rexInbox) list(split, h int) int {
	for y := 3; y < h-3; y++ {
		v.text(split, y, 1, "│", v.dim)
	}
	visible := (h - 6) / 3
	n := len(v.items)
	first := max(0, min(n-visible, v.index-visible/2))
	for i := first; i < min(n, first+visible); i++ {
		row := v.items[i]
		y := 4 + (i-first)*3
		st := v.bold
		if i == v.index {
			st = v.accent
			v.text(2, y, 1, "▎", st)
			v.text(2, y+1, 1, "▎", st)
		}
		v.text(4, y, split-6, row.name, st)
		v.text(4, y+1, split-6, row.message, v.dim)
		v.region(1, y-1, split-1, 3, hit.Row, i)
	}
	return split + 4
}

func (v *rexInbox) detail(x, width, h int) {
	q := v.items[v.index]
	pos := strconv.Itoa(v.index+1) + " / " + strconv.Itoa(len(v.items))
	v.text(x, 4, width-len(pos)-1, q.name, v.accent)
	v.text(x+width-len(pos), 4, len(pos), pos, v.dim)
	v.text(x, 5, width, q.source, v.dim)
	lines := cellstr.Wrap(q.message, width, cellstr.WrapOptions{})
	mainLines := len(lines)
	if q.detail != "" {
		lines = append(lines, "")
		lines = append(lines, cellstr.Wrap(q.detail, width, cellstr.WrapOptions{})...)
	}
	room := h - 13
	v.scroll = min(v.scroll, max(0, len(lines)-room))
	for i := v.scroll; i < min(len(lines), v.scroll+room); i++ {
		st := v.bold
		if i >= mainLines {
			st = 0
		}
		v.text(x, 7+i-v.scroll, width, lines[i], st)
	}
	if len(lines) > room {
		v.hint(x, h-6, 7, "PgUp", "")
		v.hint(x+6, h-6, 6, "PgDn", "")
	}
	y := min(h-5, 9+len(lines))
	if len(q.answers) == 0 {
		v.text(x, y, width, "Answer in the original pane.", v.dim)
		return
	}
	v.choice = min(v.choice, len(q.answers)-1)
	start := v.choice
	left := width - cellstr.Width(q.answers[start].label) - 2
	for start > 0 {
		left -= cellstr.Width(q.answers[start-1].label) + 4
		if left < 0 {
			break
		}
		start--
	}
	for i := start; i < len(q.answers) && width > 0; i++ {
		style := v.bold
		if i == v.choice {
			style = v.active
		}
		size := v.text(x, y, width, " "+q.answers[i].label+" ", style)
		v.region(x, y, size, 1, hit.Button, i)
		x += size + 2
		width -= size + 2
	}
}
