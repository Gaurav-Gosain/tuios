package main

import (
	"cmp"
	"crypto/rand"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
)

type rexComment struct {
	Note    review.Note
	Receipt string
	Read    bool
	Queued  bool
}

type rexSection struct {
	first, last int
	md          kit.Markdown
	table       bool
	code        *kit.Code
}

type rexCode struct{ *kit.Code }

func (c rexCode) Height(_ *ui.Frame, w int) int { return 1 + c.Code.Height(w) }

func (c rexCode) Draw(f *ui.Frame, r cell.Rect) {
	f.TextCut(r.X+1, r.Y, c.Language(), f.Style(ui.TextMuted, 0), r.W-2)
	r.Y++
	r.H--
	c.Code.Draw(f, r)
}

func (d *rexDocument) loadPlan(source string) {
	lines := strings.Split(source, "\n")
	if d.Line > 0 && d.Line <= len(d.lines) {
		if n, found := review.Anchor(lines, d.Line, d.lines[d.Line-1]); found {
			d.Line = n
		}
	}
	d.Line = max(1, min(d.Line, len(lines)))
	d.lines = lines
	d.blocks = nil
	d.heads = nil
	for i := 0; i < len(lines); {
		start := i
		t := strings.TrimSpace(lines[i])
		i++

		section := rexSection{first: start + 1}
		switch {
		case strings.HasPrefix(t, "#"):
			d.heads = append(d.heads, start+1)
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			section.code = &kit.Code{NoHeader: true, Wrap: true}
			code := section.code
			section.md.Embed = func(lang, src string) kit.Embed {
				code.Lang, code.Source = lang, src
				return rexCode{code}
			}
			for i < len(lines) {
				i++
				if strings.HasPrefix(strings.TrimSpace(lines[i-1]), t[:3]) {
					break
				}
			}
		case strings.Contains(t, "|") && i < len(lines) && strings.Contains(lines[i], "--") && strings.Contains(lines[i], "|"):
			section.table = true
			for i < len(lines) && strings.Contains(lines[i], "|") {
				i++
			}
		}
		section.last = i
		section.md.ID = hit.ID(start + 1)
		section.md.Source = strings.Join(lines[start:i], "\n")
		d.blocks = append(d.blocks, section)
	}
}

func (d *rexDocument) location(n review.Note) (int, bool) {
	if i, ok := review.Anchor(d.lines, n.Line, n.Quote); ok {
		return i, true
	}
	return min(n.Line, len(d.lines)), false
}

func (v *rexBlockView) documentMove(method string, from rexCaller) {
	d := v.doc
	if d.asking != "" || v.sending {
		return
	}
	v.note = ""
	switch method {
	case "next", "previous", "more", "less":
		step := 1
		if method == "more" || method == "less" {
			step = max(1, v.page)
		}
		if method == "previous" || method == "less" {
			step = -step
		}
		d.Line = max(1, min(len(d.lines), d.Line+step))
	case "forward", "back":
		if len(d.heads) > 0 {
			next := d.heads[0]
			if method == "forward" {
				for _, n := range d.heads {
					if n > d.Line {
						next = n
						break
					}
				}
			} else {
				next = d.heads[len(d.heads)-1]
				for _, n := range d.heads {
					if n >= d.Line {
						break
					}
					next = n
				}
			}
			d.Line = next
		}
	case "notes":
		next, first := 0, 0
		for _, n := range d.Notes {
			line, _ := d.location(n.Note)
			if first == 0 || first > line {
				first = line
			}
			if line > d.Line && (next == 0 || next > line) {
				next = line
			}
		}
		if first != 0 {
			d.Line = cmp.Or(next, first)
		}
	case "comment", "answer", "author":
		if d.problem != "" || len(d.lines) == 0 || from.Client == "" {
			return
		}
		if method == "author" || d.Agent == "" && d.Window == "" {
			v.chooseAuthor(from, method != "author")
		} else {
			v.comment(from)
		}
	}
	v.draw()
}

func (v *rexBlockView) chooseAuthor(from rexCaller, then bool) {
	d := v.doc
	d.choices = map[string]*rexQuestion{}
	var options []map[string]any
	for _, q := range v.agents {
		if q.rx == nil || q.record.Owner.PID == 0 || q.record.Owner.Name == "tuios" {
			continue
		}
		id := strconv.Itoa(len(options) + 1)
		d.choices[id] = q
		options = append(options, map[string]any{"id": id, "title": q.label() + " / " + q.source})
	}
	if len(options) == 0 {
		v.note = "No Rex agent found. Set the author when you open the plan."
		return
	}
	if v.prompt(from, map[string]any{"kind": "pick", "title": "Who wrote this plan?", "items": options}) {
		d.asking = "author"
		if then {
			d.asking = "choose"
		}
		d.caller = from
	}
}

func (v *rexBlockView) author() *rexQuestion {
	d := v.doc
	for _, q := range v.agents {
		if q.rx != nil && q.block.BlockID == d.Agent && q.record.Owner.PID > 0 && q.record.Owner.Name != "tuios" {
			if d.author != nil && (q.record.Owner != d.author.record.Owner || q.record.ID != d.author.record.ID) {
				continue
			}
			return q
		}
	}
	return nil
}

func (v *rexBlockView) comment(from rexCaller) {
	d := v.doc
	target := d.Window
	if d.Window == "" {
		q := v.author()
		if q == nil {
			v.note = "The author changed. Choose the author again."
			return
		}
		if q.state == "blocked" {
			v.note = "The author is waiting. Answer in Inbox first."
			return
		}
		d.author = q
		target = q.label()
	}
	n := d.Line
	if c, ok := d.panel.(*rexChanges); ok {
		if n < 1 || n > len(c.lines) {
			return
		}
		d.draft = c.lines[n-1].note()
		if d.draft.Line <= 0 {
			v.note = "Select a line of text."
			return
		}
	} else {
		d.draft = review.Note{Path: filepath.Base(d.File), Line: n, Side: review.SideNew, Quote: review.CleanQuote(d.lines[n-1]), By: review.ByShell}
	}
	title := "Send to " + plainLine(target) + "   " + plainLine(d.draft.Path) + ":" + strconv.Itoa(d.draft.Line) + "   " + d.draft.Quote
	if v.prompt(from, map[string]any{"kind": "input", "title": title, "confirm": "Send"}) {
		d.asking = "comment"
	}
}

func (v *rexBlockView) documentReply(m rexMessage) {
	d := v.doc
	if d.asking == "" || v.seq != m.Event.Payload.ID {
		return
	}
	request := d.asking
	d.asking = ""
	r := m.Event.Payload.Result
	if reply := d.reply; reply != nil {
		d.reply = nil
		if r.Reason == "" {
			reply(r.IDs, r.Text)
		} else {
			v.note = "Canceled."
		}
		v.draw()
		return
	}
	if r.Reason != "" {
		v.note = "No comment sent."
		v.draw()
		return
	}
	if request != "comment" {
		if len(r.IDs) == 1 {
			if q := d.choices[r.IDs[0]]; q != nil {
				d.author = q
				d.Agent = q.block.BlockID
				d.Window = ""
				if request == "choose" {
					v.comment(d.caller)
				}
			}
		}
		d.choices = nil
		v.draw()
		return
	}
	n := d.draft
	n.Text = review.CleanText(plainLine(r.Text))
	if n.Text == "" || len(n.Text) > review.TextMax {
		v.note = "Check the comment length. Try again."
		v.draw()
		return
	}
	if c, ok := d.panel.(*rexChanges); ok {
		if c.find(n) == 0 || d.problem != "" {
			v.note = "The change moved. Check it again."
			v.draw()
			return
		}
	} else if line, ok := review.Anchor(d.lines, n.Line, n.Quote); ok && d.problem == "" {
		n.Line = line
	} else {
		v.note = "The line changed. Review it again."
		v.draw()
		return
	}
	n.At = time.Now().UnixNano()
	item := rexComment{Note: n, Receipt: rand.Text()}
	opts, q := d.rexFileOptions, d.author
	v.sending = true
	v.note = "Sending…"
	v.draw()
	go func() {
		ok := item.deliver(v.id, opts, q)
		v.feed <- func() {
			v.sending = false
			if ok {
				v.note = ""
				d.Notes = append(d.Notes, item)
			} else {
				v.note = "Could not confirm delivery. Check the author."
			}
			v.draw()
		}
	}()
}

func (c *rexComment) deliver(block string, opts rexFileOptions, q *rexQuestion) bool {
	n := &c.Note
	receipt, _ := jsonx.Marshal(map[string]any{"receipt": c.Receipt})
	ack := "After reading, run rex block call -b " + shquote.Word(block) + " read_note " + shquote.Quote(string(receipt))
	if opts.Window != "" {
		rel := n.Path
		if opts.File != "" {
			_, _, root, ok := gitstate.Locate(filepath.Dir(opts.File))
			if !ok {
				return false
			}
			var err error
			rel, err = filepath.Rel(root, opts.File)
			if err != nil {
				return false
			}
			n.Path = rel
		}
		client, err := rexPaneClient(opts.Host)
		if err != nil {
			return false
		}
		defer client.Close()
		raw, err := client.Call("review-note", map[string]any{"session": opts.Session, "window": opts.Window, "action": "add", "path": rel, "side": n.Side, "line": n.Line, "quote": n.Quote, "text": n.Text + "\n" + ack})
		var added struct{ ID string }
		if err != nil || jsonx.Unmarshal(raw, &added) != nil || added.ID == "" {
			return false
		}
		n.ID = added.ID
		raw, err = client.Call("send-review", map[string]any{"session": opts.Session, "window": opts.Window, "ids": []string{n.ID}})
		var res struct{ Delivering bool }
		if err != nil || jsonx.Unmarshal(raw, &res) != nil {
			return false
		}
		c.Queued = !res.Delivering
	} else {
		text := review.Compose(review.Message{From: "Rex", SenderBy: review.ByShell, Notes: []review.Note{*n}}) + "\n" + ack
		if !q.sendText(text) {
			return false
		}
	}
	n.SentAt = time.Now().UnixNano()
	return true
}

func (q *rexQuestion) sendText(text string) bool {
	if q == nil || q.rx == nil {
		return false
	}
	if _, _, ok := q.readScreen(); !ok {
		return false
	}
	recs, err := q.rx.ProgramStatus(q.block, 0)
	if err != nil {
		return false
	}
	found := false
	for _, r := range recs {
		if r.State == "blocked" {
			return false
		}
		if r.Owner == q.record.Owner && r.ID == q.record.ID && r.App == q.record.App {
			found = true
		}
	}
	if !found {
		return false
	}
	_, err = q.rx.BlockCall(q.block, "com.superlogical.terminal.input", map[string]any{"parts": []map[string]any{{"paste": text}, {"key": "enter"}}})
	return err == nil
}

func (v *rexBlockView) ackNote(receipt string) {
	for i := range v.doc.Notes {
		n := &v.doc.Notes[i]
		if receipt != "" && n.Receipt == receipt {
			n.Read = true
			v.draw()
			return
		}
	}
}

type rexNoteRow struct {
	text  string
	style uint16
}

func (v *rexBlockView) noteRows(w int) map[int][]rexNoteRow {
	d := v.doc
	rows := map[int][]rexNoteRow{}
	add := func(line int, text string, st uint16) {
		for _, s := range cellstr.Wrap(text, w, cellstr.WrapOptions{}) {
			rows[line] = append(rows[line], rexNoteRow{s, st})
		}
	}
	for _, c := range d.Notes {
		n := c.Note
		line, found := d.location(n)
		state := "Sent"
		if c.Queued {
			state = "Queued"
		}
		if c.Read {
			state = "Read"
		}
		if !found {
			state = "Changed"
		}
		add(line, state+"  ·  "+n.Text, v.key)
		if !found {
			add(line, "− "+n.Quote, v.bad)
			if line > 0 && line <= len(d.lines) {
				add(line, "+ "+d.lines[line-1], v.good)
			}
		}
	}
	return rows
}

func (v *rexBlockView) drawDocument(w, h int) {
	d := v.doc
	split := 0
	if w >= 86 {
		split = min(34, w/4)
	}
	title := "Plan  /  " + plainLine(filepath.Base(d.File))
	v.chrome(title, strconv.Itoa(len(d.Notes))+" notes", split)
	x := 2
	if split > 0 {
		x = split + 3
		v.outline(split, h)
	}
	if d.problem != "" {
		v.text(x, 4, w-x-2, d.problem, v.bold)
		return
	}
	if d.lines == nil {
		return
	}
	yend := h - 5
	v.page = max(1, h-10)
	gutter := len(strconv.Itoa(len(d.lines))) + 3
	width := w - x - gutter - 2
	rows := v.noteRows(width - 3)
	type placement struct{ first, last, y, h int }
	layout := make([]placement, len(d.blocks))
	y, focus := 0, 0
	bottom := 0
	for i := range d.blocks {
		b := &d.blocks[i]
		height := max(1, b.md.Height(v.frame, width))
		layout[i] = placement{b.first, b.last, y, height}
		if d.Line >= b.first && d.Line <= b.last {
			off := d.Line - b.first
			if b.code != nil && off > 0 {
				row := 1
				for row < height && b.code.SourceLine(row-1) < off {
					row++
				}
				off = row
			}
			if b.table && off > 0 {
				off--
			}
			focus = y + min(off, max(0, height-1))
			bottom = focus + 1
			if b.first == b.last {
				bottom = y + height + len(rows[b.first])
			}
		}
		y += height
		for j := b.first; j <= b.last; j++ {
			y += len(rows[j])
		}

	}
	if focus < v.scroll {
		v.scroll = focus
	}
	if bottom > v.scroll+h-9 {
		v.scroll = min(focus, bottom-h+9)
	}
	v.scroll = max(0, min(v.scroll, max(0, y-(h-9))))
	clip := v.frame.Cut(cell.Rect{X: x, Y: 3, W: w - x - 2, H: h - 8})
	for i, pos := range layout {
		y := pos.y + 4 - v.scroll
		if y >= yend {
			break
		}
		if y+pos.h > 3 {
			d.blocks[i].md.Draw(v.frame, cell.Rect{X: x + gutter, Y: y, W: width, H: pos.h})
			for j := 0; j < pos.h; j++ {
				if y+j < 3 || y+j >= yend {
					continue
				}
				line := pos.first + j
				if c := d.blocks[i].code; c != nil && j > 0 {
					line = pos.first + c.SourceLine(j-1)
				}
				if d.blocks[i].table && j > 0 {
					line++
				}
				line = min(line, pos.last)
				if y+j == focus+4-v.scroll {
					line = d.Line
				}
				if (j == 0 || pos.first != pos.last) && (d.lines[line-1] != "" || d.Line == line) {
					num := strconv.Itoa(line)
					st := v.dim
					if line == d.Line {
						st = v.accent
						v.text(x, y+j, 1, "▎", st)
					}
					v.text(x+gutter-2-len(num), y+j, len(num), num, st)
				}
				v.region(x, y+j, width+gutter, 1, hit.Row, line)
			}
		}
		y += pos.h
		for j := pos.first; j <= pos.last; j++ {
			for _, s := range rows[j] {
				if y >= 3 && y < yend {
					v.fill(x+gutter, y, width, 1, v.panel)
					v.text(x+gutter+1, y, width-2, s.text, s.style)
					v.region(x, y, width+gutter, 1, hit.Row, j)
				}
				y++
			}
		}
	}
	v.frame.Restore(clip)
	label := cmp.Or(d.Window, "Choose author")
	if q := v.author(); q != nil {
		label = q.label()
	}
	if v.note != "" {
		label = v.note
	} else {
		label = "Line " + strconv.Itoa(d.Line) + "  ·  " + label
	}
	v.text(x, yend+1, w-x-2, label, v.dim)
	pos := v.hint(2, h-2, 1, "↑", "")
	pos = v.hint(pos, h-2, 0, "↓", "")
	pos = v.hint(pos, h-2, 8, "c", " Comment")
	if w >= 40 {
		pos = v.hint(pos, h-2, 9, "n", " Note")
	}
	if w >= 60 {
		v.hint(pos, h-2, 10, "a", " Author")
	}
}

func (v *rexBlockView) outline(split, h int) {
	d := v.doc
	v.text(2, 4, split-4, "Outline", v.bold)
	active := 0
	for i, n := range d.heads {
		if d.Line >= n {
			active = i
		}
	}
	y := 6
	for i := max(0, active-(h-12)/2); i < len(d.heads) && y < h-6; i++ {
		n := d.heads[i]
		st := v.dim
		if i == active {
			st = v.key
			v.fill(1, y, split-2, 1, v.panel)
		}
		v.text(2, y, split-4, strings.TrimLeft(d.lines[n-1], "# "), st)
		v.region(1, y, split-1, 1, hit.Row, n)
		y += 2
	}
	if len(d.Notes) > 0 && y < h-6 {
		v.text(2, y, split-4, "Comments", v.bold)
		y += 2
		for _, n := range d.Notes {
			if y >= h-4 {
				break
			}
			line, _ := d.location(n.Note)
			v.text(2, y, split-4, strconv.Itoa(line)+"  "+n.Note.Text, v.dim)
			v.region(1, y, split-1, 1, hit.Row, line)
			y += 2
		}
	}
}
