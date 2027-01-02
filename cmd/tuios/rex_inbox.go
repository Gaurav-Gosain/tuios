package main

import (
	"cmp"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/glint"
	"tuios.dev/ui/hit"
)

func (v *rexBlockView) text(x, y, width int, s string, style uint16) int {
	b := v.frame.Buf
	if y < 0 || y >= b.H || x >= b.W {
		return 0
	}
	return v.frame.TextCut(x, y, s, style, min(b.W-x, width))
}

func (v *rexBlockView) region(x, y, width, height int, kind hit.Kind, index int) {
	v.frame.Hits.Add(hit.Region{Rect: cell.Rect{X: x, Y: y, W: width, H: height}, Kind: kind, Index: index})
}

func (v *rexBlockView) hint(x, y, i int, key, label string) int {
	w := v.text(x, y, 12, key, v.accent)
	w += v.text(x+w, y, 13, label, v.dim)
	v.region(x, y, w, 1, hit.Area, i)
	return x + w + 2
}

func (v *rexBlockView) draw() {
	if v.stream == nil {
		return
	}
	f := v.frame
	f.Begin(time.Now())
	f.Buf.Clear()
	w, h := f.Buf.W, f.Buf.H
	v.styles()
	if v.isTML() {
		v.drawTML()
	} else if w < 28 || h < 14 {
		v.text(1, 0, w-1, "Enlarge the block.", v.bold)
	} else if v.doc != nil {
		if v.doc.panel != nil {
			v.doc.panel.draw(v, w, h)
		} else {
			v.drawDocument(w, h)
		}
	} else {
		v.layout(w, h)
	}
	v.output = v.encoder.Encode(v.output, f.Buf, cell.Cursor{})
	if len(v.output) != 0 {
		_, _ = v.stream.Write(v.output)
		v.output = v.output[:0]
	}
}

func (v *rexBlockView) layout(w, h int) {
	n := len(v.items)
	split := 0
	if w >= 80 && n > 0 {
		split = min(48, w*36/100)
	}
	count := strconv.Itoa(v.waiting) + " waiting"
	if v.waiting == 0 && n > 0 {
		count = strconv.Itoa(n) + " agents"
	}
	v.chrome("Inbox", count, split)
	v.hint(w-11, h-2, 5, "r", " Refresh")
	x := 2
	if n > 0 {
		label := ""
		if w >= 60 {
			label = " Question"
			if v.waiting == 0 {
				label = " Agent"
			}
		}
		pos := v.hint(2, h-2, 1, "↑", "")
		pos = v.hint(pos, h-2, 0, "↓", label)
		if v.waiting > 0 {
			pos = v.hint(pos, h-2, 3, "←", "")
			if label != "" {
				label = " Answer"
			}
			pos = v.hint(pos, h-2, 2, "→", label)
			if w >= 40 {
				v.hint(pos, h-2, 4, "Enter", " Send")
			}
		}
		if split > 0 {
			v.list(split, h)
			x = split + 3
		}
	}
	width := w - x - 2
	switch {
	case v.receipt != nil:
		q := v.receipt
		v.text(x, 4, width, q.name, v.bold)
		v.fill(x, 6, width, 3, v.panel)
		v.text(x+1, 7, width-2, "✓ Sent  "+v.sent, v.good)
		now := "Waiting for the next update."
		for _, cur := range v.agents {
			if cur.id == q.id && cur != q {
				now = cur.state + "  ·  " + cur.message
			}
		}
		v.text(x, 10, width, now, v.dim)
	case n == 0:
		v.text(x, h/2-1, width, "No agents are reporting yet.", v.bold)
		v.text(x, h/2+1, width, "Start an agent in Rex or tuios.", v.dim)
	case v.waiting == 0 && split == 0:
		v.list(w, h)
	default:
		v.detail(x, width, h)
	}
	notice := cmp.Or(v.problem, v.note)
	if v.pending != nil {
		notice = "Confirm in the Rex app."
	}
	if notice != "" {
		v.fill(x, h-4, width, 1, 0)
		v.text(x, h-4, width, notice, v.accent)
	}
}

func (q *rexQuestion) age() string {
	if q.since.IsZero() || q.since.Unix() == 0 {
		return ""
	}
	minutes := int(time.Since(q.since).Minutes())
	if minutes < 1 {
		return "now"
	}
	if minutes < 60 {
		return strconv.Itoa(minutes) + "m"
	}
	return strconv.Itoa(minutes/60) + "h " + strconv.Itoa(minutes%60) + "m"
}

func (q *rexQuestion) label() string {
	if q.name == q.agent || q.agent == "" {
		return q.name
	}
	return q.name + " · " + q.agent
}

func (v *rexBlockView) list(split, h int) {
	rows := 4
	if h < 18 {
		rows = 3
	}
	visible := max(1, (h-7)/rows)
	n := len(v.items)
	first := max(0, min(n-visible, v.index-visible/2))
	for i := first; i < min(n, first+visible); i++ {
		q := v.items[i]
		y := 3 + (i-first)*rows
		w := split - 6
		top, sub := v.bold, v.dim
		if i == v.index {
			v.fill(1, y+1, split-2, rows-1, v.panel)
			top, sub = v.key, v.muted
		}
		mark := "●"
		if q.state != "blocked" {
			mark = "◌"
			if q.state == "done" {
				mark = "✓"
			}
		}
		v.text(2, y+1, 1, mark, top)
		age := q.age()
		v.text(4, y+1, w-len(age)-1, q.label(), top)
		v.text(split-2-len(age), y+1, len(age), age, sub)
		lines := cellstr.Wrap(q.message, w, cellstr.WrapOptions{})
		for j := 0; j < min(rows-2, len(lines)); j++ {
			s := lines[j]
			if j == rows-3 && j+1 < len(lines) {
				s = cellstr.Cut(s, w-1, "") + "…"
			}
			v.text(4, y+2+j, w, s, sub)
		}
		v.region(1, y, split-1, rows, hit.Row, i)
	}
}

func (q *rexQuestion) context() (string, string, string) {
	detail := strings.TrimSpace(q.detail)
	before := ""
	title := "Terminal"
	lines := strings.Split(detail, "\n")
	for i, s := range lines {
		t := strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(t, "diff --git "), strings.HasPrefix(t, "@@ "), strings.HasPrefix(t, "--- "), strings.HasPrefix(t, "- "), strings.HasPrefix(t, "+ "):
			title = "Proposed edit"
		case strings.HasPrefix(t, "$ "), strings.HasPrefix(t, "❯ "), strings.HasPrefix(t, "Bash("), strings.HasPrefix(t, "Command:"):
			title = "Command"
		case strings.HasPrefix(t, "# "), strings.HasPrefix(t, "Plan:"):
			title = "Plan"
		default:
			continue
		}
		detail = strings.Join(lines[i:], "\n")
		break
	}
	if prefix, _, ok := strings.Cut(plainText(q.screen), detail); ok && detail != "" {
		for s := range strings.SplitSeq(prefix, "\n") {
			if t := strings.TrimSpace(s); t != "" && t != q.message {
				before = t
			}
		}
	}
	if detail == q.message {
		detail = ""
	}
	return title, before, detail
}

func (v *rexBlockView) snippet(x, y, w int, s string, diff bool) {
	st := v.panel
	switch {
	case diff && strings.HasPrefix(s, "+"):
		st = v.good
	case diff && strings.HasPrefix(s, "-"):
		st = v.bad
	case strings.HasPrefix(s, "@@"), strings.HasPrefix(s, "#"):
		st = v.key
	}
	if st != v.panel {
		v.text(x, y, w, s, st)
		return
	}
	_, tokens := glint.ByName("bash").Line(glint.State{}, s, nil)
	for start, t := range glint.Spans(tokens) {
		st = v.panel
		part := s[start:t.End()]
		switch t.Class().Category() {
		case glint.Keyword, glint.Operator:
			st = v.key
		case glint.String, glint.Number:
			st = v.literal
		case glint.Comment:
			st = v.muted
		default:
			if t.Class() == glint.NameBuiltin || strings.HasPrefix(part, "-") || start == 0 {
				st = v.code
			}
		}
		n := v.text(x, y, w, part, st)
		x += n
		w -= n
	}
}

func (v *rexBlockView) detail(x, width, h int) {
	q := v.items[v.index]
	age := q.age()
	v.text(x, 4, width-len(age)-1, q.label(), v.bold)
	v.text(x+width-len(age), 4, len(age), age, v.dim)
	meta := q.source
	if q.folder != "" {
		meta += " / " + filepath.Base(q.folder)
	}
	if q.branch != "" {
		meta += " · " + q.branch
		if cellstr.Width(meta) > width && q.folder != "" {
			meta = filepath.Base(q.folder) + " · " + q.branch
		}
	}
	v.text(x, 5, width, meta, v.dim)
	y := 7
	if h < 18 {
		y = 6
	}
	bottom := h - 7
	if len(q.answers) == 0 && q.state != "blocked" {
		bottom = h - 4
	}
	questions := cellstr.Wrap(q.message, width, cellstr.WrapOptions{})
	title, before, detail := q.context()
	var lines []string
	if detail != "" {
		for s := range strings.SplitSeq(strings.ReplaceAll(detail, "\t", "    "), "\n") {
			indent := ""
			if title == "Command" {
				rest := strings.TrimLeft(s, " ")
				indent = s[:min(len(s)-len(rest), width-6)]
				s = s[len(indent):]
			}
			first := indent
			if title == "Command" && (strings.HasPrefix(s, "$ ") || strings.HasPrefix(s, "❯ ")) {
				first += s[:strings.IndexByte(s, ' ')+1]
				s = s[strings.IndexByte(s, ' ')+1:]
				indent += "  "
			}
			for _, part := range cellstr.Wrap(s, width-4-len(indent), cellstr.WrapOptions{}) {
				lines = append(lines, first+part)
				first = indent
			}
		}
	}
	gap := 0
	if len(lines) > 0 {
		gap = 3
	}
	var previous []string
	if before != "" {
		previous = cellstr.Wrap(before, width-8, cellstr.WrapOptions{})
		gap += 1 + len(previous)
	}
	room := bottom - y + 1
	total := len(questions) + gap + len(lines)
	if total > room && h >= 18 {
		bottom = h - 9
		room = bottom - y + 1
	}
	v.page = max(1, room-1)
	v.scroll = min(v.scroll, max(0, total-room))
	y -= v.scroll
	top := y + v.scroll
	for _, s := range questions {
		if y >= top && y <= bottom {
			v.text(x, y, width, s, v.bold)
		}
		y++
	}
	if before != "" {
		y++
		for i, line := range previous {
			if y >= top && y <= bottom {
				if i == 0 {
					v.text(x, y, 8, "Before", v.dim)
				}
				v.text(x+8, y, width-8, line, 0)
			}
			y++
		}
	}
	if len(lines) > 0 {
		y++
		end := min(bottom, y+1+len(lines))
		if start := max(top, y); start <= end {
			v.fill(x, start, width, end-start+1, v.panel)
		}
		if y >= top && y <= bottom {
			v.text(x+2, y, width-4, title, v.key)
		}
		y += 2
		for i := max(0, top-y); i < len(lines) && y+i <= bottom; i++ {
			v.snippet(x+2, y+i, width-4, lines[i], title == "Proposed edit")
		}
	}
	if total > room {
		pager := h - 7
		if h < 18 {
			pager = h - 6
		}
		v.hint(x, pager, 7, "PgUp", "")
		v.hint(x+6, pager, 6, "PgDn", "")
		v.text(x+13, pager, width-13, strconv.Itoa(v.scroll+1)+" / "+strconv.Itoa(total), v.dim)
	}
	if q.state == "blocked" || len(q.answers) > 0 {
		at := min(top+total+1, h-5)
		if total > room {
			at = h - 5
		}
		v.buttons(q, x, at, width)
	}
}

func (v *rexBlockView) buttons(q *rexQuestion, x, y, width int) {
	if len(q.answers) == 0 {
		v.text(x, y, width, "Answer in the original pane.", v.dim)
		return
	}
	v.choice = min(v.choice, len(q.answers)-1)
	start := v.choice
	left := width - cellstr.Width(q.answers[start].label) - 5
	for start > 0 {
		left -= cellstr.Width(q.answers[start-1].label) + 7
		if left < 0 {
			break
		}
		start--
	}
	for i := start; i < len(q.answers) && width > 5; i++ {
		style := v.panel
		if i == v.choice {
			style = v.active
		}
		key := overlay.EnterGlyph
		if i < 9 {
			key = strconv.Itoa(i + 1)
		}
		label := cellstr.Cut(q.answers[i].label, width-5, "…")
		size := v.text(x, y, width, " "+key+"  "+label+" ", style)
		v.region(x, y, size, 1, hit.Button, i)
		if width-size >= 2 && i+1 < len(q.answers) {
			v.fill(x+size, y, 2, 1, v.line)
		}
		x += size + 2
		width -= size + 2
	}
}
