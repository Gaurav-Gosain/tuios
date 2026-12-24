package app

import (
	"strings"
	"time"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "chat", Order: -60, New: newChatDemo, App: true, Icon: 0xf086, Label: "Chat"})
}

var (
	chatName     = ui.DefineSlot("gallery.chat.name", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	chatOk       = ui.DefineSlot("gallery.chat.ok", ui.Spec{Bg: ui.Down, Fg: ui.Text, Tone: ui.Success})
	chatTool     = ui.DefineSlot("gallery.chat.tool", ui.Spec{Bg: ui.Down, Fg: ui.Muted})
	chatToolOver = ui.DefineSlot("gallery.chat.tool.hover", ui.Spec{Bg: ui.Down, Fg: ui.Ink})
	chatToolOut  = ui.DefineSlot("gallery.chat.tool.out", ui.Spec{Bg: ui.Down, Fg: ui.Faint})
	chatSel      = ui.DefineSlot("gallery.chat.sel", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
)

type toolCall struct {
	title string
	out   []string
	open  bool
}

type message struct {
	who   string
	at    string
	text  string
	tool  *toolCall
	start time.Time
	doc   kit.Markdown
}

type thread struct {
	name, last string
	unread     int
}

var chatThreads = []thread{
	{"Ada Kestrel", "Done. All green.", 0},
	{"Release crew", "Tagging after the train lands.", 3},
	{"Sam Ortiz", "Can you look at the toast gap?", 1},
	{"Design", "New tokens are in.", 0},
	{"Lee Park", "Thanks!", 0},
}

type reply struct {
	text string
	tool *toolCall
}

var chatReplies = []reply{
	{text: "Good call. I moved the exit into the shared **presence**, so every overlay gets it for free. Here is the part that matters:\n\n" +
		"§§§go\nif p.pending && now.After(p.start) {\n\tp.start, p.pending = now, false\n}\n§§§",
		tool: &toolCall{title: "go test ./ui/... passed in 4.1 s", out: []string{"ok  tuios.dev/ui/motion  0.8 s", "ok  tuios.dev/ui/kit     3.3 s"}}},
	{text: "The board now works with the mouse and the keys:\n\n- drag a card to move it\n- §shift§ and the arrows move the focused card\n- the drop slot opens where the card will land\n\nThe notes are in the [board guide](https://tuios.dev/ui/board)."},
	{text: "Measured at 200 by 60: the busiest page draws in well under **2 ms**, and an idle gallery asks for no frames at all."},
}

const chatRate = 90

type chatDemo struct {
	msgs     []*message
	input    kit.Textarea
	sc       kit.Scroll
	reply    int
	waitFrom time.Time
	now      time.Time
	sel      int
	threads  []cell.Rect
	cols     []cell.Rect
	drawn    []*message
	tools    []toolHit
	opened   string
	openedAt time.Time
}

type toolHit struct {
	r cell.Rect
	t *toolCall
}

func newChatDemo() Demo {
	d := &chatDemo{}
	d.input = kit.Textarea{ID: hit.Key("gallery.chat.input"), Placeholder: "Write a message. Enter sends, shift+enter adds a line.", MinRows: 1, MaxRows: 5, Pad: 1}
	d.sc = kit.Scroll{ID: hit.Key("gallery.chat.scroll")}
	d.sc.Follow = true
	seed := []struct{ who, at, text string }{
		{"Lee Park", "09:41", "Morning. The gallery build on **main** is green again."},
		{"Ada Kestrel", "09:43", "Great. I will take the board page next: four columns, drag with the mouse, move with the keys."},
		{"Sam Ortiz", "09:58", "Can the toasts glide up when one closes? Now they jump and leave a gap for a frame."},
		{"Ada Kestrel", "10:00", "Yes. The slot now closes while the toast fades, so the rest move up in the same motion."},
		{"Sam Ortiz", "10:01", "Here is the shot from the photo card. The cover fit looks right to me now.\n\n![Sand dunes at dusk](dunes.jpg)"},
		{"Sam Ortiz", "10:02", "The owner says dialogs do not animate when they close. Can you take a look?"},
		{"Ada Kestrel", "10:04", "Found it. Close got the clock of the last frame, which is *seconds old* in an idle app, so the exit was over before it was drawn. See the [motion notes](https://tuios.dev/ui/motion)."},
		{"You", "10:05", "Nice. Fix it once in the shared code, not per part."},
	}
	for _, s := range seed {
		d.add(&message{who: s.who, at: s.at, text: s.text})
	}
	d.msgs[3].tool = &toolCall{title: "edit ui/kit/toast.go", out: []string{"+12 -4 lines", "slot height follows the fade"}}
	d.msgs[6].tool = &toolCall{title: "read ui/motion/presence.go", out: []string{"212 lines", "Close takes the clock of the last frame"}}
	return d
}

func (d *chatDemo) add(m *message) {
	m.text = strings.ReplaceAll(m.text, "§", "`")
	m.doc = kit.Markdown{ID: hit.Key("gallery.chat.msg").Sub(len(d.msgs)), Name: "message", Source: m.text,
		Image: func(url, alt string) kit.Embed {
			if url == "dunes.jpg" {
				return kit.Picture(&kit.Image{Data: dunes(), Alt: alt, Fit: kit.FitCover}, 9)
			}
			return nil
		}}
	if !m.start.IsZero() {
		m.doc.Source = ""
	}
	d.msgs = append(d.msgs, m)
}

func (m *message) streaming(now time.Time) bool {
	return !m.start.IsZero() && now.Sub(m.start) < time.Duration(len(m.text)+1)*time.Second/chatRate
}

func (m *message) shown(now time.Time) string {
	if !m.streaming(now) {
		return m.text
	}
	n := min(max(0, int(now.Sub(m.start).Seconds()*chatRate)), len(m.text))
	for n > 0 && n < len(m.text) && !utf8.RuneStart(m.text[n]) {
		n--
	}
	return m.text[:n]
}

func (d *chatDemo) streaming() bool {
	return len(d.msgs) > 0 && d.msgs[len(d.msgs)-1].streaming(d.now)
}

func (d *chatDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent {
		return d.mouse(ev)
	}
	if ev.Is("tab", "shift+tab", "ctrl+t", "ctrl+d") {
		return ui.Action{}
	}
	switch {
	case ev.Is("pgup"):
		d.sc.Page(-1)
		return ui.Action{Kind: ui.Handled}
	case ev.Is("pgdown"):
		d.sc.Page(1)
		return ui.Action{Kind: ui.Handled}
	case ev.Is("ctrl+home"):
		d.sc.Top()
		return ui.Action{Kind: ui.Handled}
	case ev.Is("ctrl+end"):
		d.sc.End()
		return ui.Action{Kind: ui.Handled}
	case ev.Is("ctrl+c", "esc"):
		for _, m := range d.msgs {
			if a := m.doc.Update(ev); a.Used() {
				return a
			}
		}
	case ev.Is("shift+enter", "alt+enter"):
		d.input.Update(ui.Key("ctrl+j"))
		return ui.Action{Kind: ui.Handled}
	}
	switch a := d.input.Update(ev); a.Kind {
	case ui.Activate:
		text := strings.TrimSpace(a.Text)
		if text == "" || d.streaming() {
			return ui.Action{Kind: ui.Handled}
		}
		d.add(&message{who: "You", at: "now", text: text})
		d.input.Reset()
		d.waitFrom = d.now
		d.sc.End()
		return ui.Action{Kind: ui.Handled}
	case ui.None:
		if ev.Kind == ui.KeyEvent && ev.Text != "" {
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	default:
		return a
	}
}

func (d *chatDemo) mouse(ev ui.Event) ui.Action {
	m := ev.Mouse
	if m.Action == ui.Press {
		for i, r := range d.threads {
			if inRect(r, m.X, m.Y) {
				d.sel = i
				return ui.Action{Kind: ui.Handled}
			}
		}
		if m.Button == ui.Left {
			for _, t := range d.tools {
				if inRect(t.r, m.X, m.Y) {
					t.t.open = !t.t.open
					return ui.Action{Kind: ui.Handled}
				}
			}
		}
	}
	if a := d.sc.Update(ev); a.Used() {
		return a
	}
	var got ui.Action
	for _, msg := range d.msgs {
		if !d.isDrawn(msg) {
			if m.Action == ui.Press {
				msg.doc.ClearSelection()
			}
			continue
		}
		a := msg.doc.Update(ev)
		if a.Kind == ui.Activate && a.Text != "" {
			d.opened, d.openedAt = a.Text, d.now
		}
		if a.Used() && !got.Used() {
			got = a
		}
	}
	if got.Used() {
		return got
	}
	return d.input.Update(ev)
}

func (d *chatDemo) isDrawn(m *message) bool {
	for _, x := range d.drawn {
		if x == m {
			return true
		}
	}
	return false
}

var chatColItems = [2]layout.Item{{Min: 26, Max: 30, Priority: 1}, {Min: 40, Grow: 1, Priority: 2}}

func (d *chatDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	if !d.waitFrom.IsZero() {
		if f.Now.Sub(d.waitFrom) >= 700*time.Millisecond {
			rp := chatReplies[d.reply%len(chatReplies)]
			m := &message{who: "Ada Kestrel", at: "now", text: rp.text, start: f.Now}
			if rp.tool != nil {
				t := *rp.tool
				m.tool = &t
			}
			d.add(m)
			d.reply++
			d.waitFrom = time.Time{}
		}
		f.Wake(f.Now.Add(50 * time.Millisecond))
	}
	if d.streaming() {
		f.Wake(f.Now.Add(time.Second / 30))
	}
	in := layout.Inset(r, 1, 2, 0, 2)
	if in.W < 40 || in.H < 8 {
		return
	}
	d.cols = layout.Row(in, 2, chatColItems[:], d.cols)
	if !d.cols[0].Empty() {
		d.drawThreads(f, d.cols[0])
	}
	d.drawConversation(f, d.cols[1])
}

func (d *chatDemo) drawThreads(f *ui.Frame, r cell.Rect) {
	in, prev := chartCard(f, r, "Messages", "")
	defer f.Restore(prev)
	d.threads = d.threads[:0]
	for i, t := range chatThreads {
		y := in.Y + i*3
		if y+2 > in.Y+in.H {
			break
		}
		row := cell.Rect{X: r.X + 1, Y: y, W: r.W - 2, H: 2}
		d.threads = append(d.threads, row)
		var st token.State
		if i == d.sel {
			st = token.Selected
		}
		id := hit.Key("gallery.chat.thread").Sub(i)
		if f.Hovered(id) {
			st |= token.Hover
		}
		f.Fill(row, f.Style(chatSel, st))
		f.Region(hit.Region{Rect: row, ID: id, Kind: hit.Row, Cursor: hit.CursorPointer, Index: i})
		kit.Avatar(f, in.X, y, t.name)
		f.TextCut(in.X+5, y, t.name, f.Style(chatName, st), in.W-9)
		f.TextCut(in.X+5, y+1, t.last, f.Style(ui.TextMuted, st), in.W-5)
		if t.unread > 0 && i != d.sel {
			kit.Badge(f, in.X+in.W-3, y, smallInt(t.unread), ui.Accent)
		}
	}
}

func (d *chatDemo) msgHeight(f *ui.Frame, m *message, tw int) int {
	m.doc.Source = m.shown(d.now)
	h := 1 + m.doc.Height(f, tw)
	if m.tool != nil && !m.streaming(d.now) {
		h += 2
		if m.tool.open {
			h += len(m.tool.out)
		}
	}
	return h + 1
}

func (d *chatDemo) drawConversation(f *ui.Frame, r cell.Rect) {
	prev := kit.Card(f, r, token.Surface)
	defer f.Restore(prev)
	name := chatThreads[d.sel].name
	kit.Avatar(f, r.X+2, r.Y+1, name)
	n := f.Text(r.X+7, r.Y+1, name, f.Style(ui.TextStrong, 0), r.W-20)
	status, tone := "online", ui.Success
	if !d.waitFrom.IsZero() || d.streaming() {
		status, tone = "writing", ui.Info
	}
	sw := kit.BadgeWidth(f, status)
	kit.Badge(f, r.X+r.W-2-sw, r.Y+1, status, tone)
	if d.opened != "" && f.Now.Sub(d.openedAt) < 4*time.Second {
		f.TextCut(r.X+9+n, r.Y+1, "Opened "+d.opened, f.Style(ui.TextFaint, 0), r.W-sw-14-n)
		f.Wake(d.openedAt.Add(4 * time.Second))
	}
	ih := min(d.input.Rows(r.W-4), 5)
	box := cell.Rect{X: r.X + 2, Y: r.Y + r.H - ih - 2, W: r.W - 4, H: ih}
	list := cell.Rect{X: r.X + 2, Y: r.Y + 3, W: r.W - 3, H: box.Y - r.Y - 4}
	if d.sel == 0 {
		d.drawMessages(f, list)
	} else {
		d.drawn, d.tools = d.drawn[:0], d.tools[:0]
		f.Text(list.X, list.Y, "No messages in this thread yet.", f.Style(ui.TextFaint, 0), list.W)
	}
	d.input.Draw(f, box, token.Focused)
}

func (d *chatDemo) drawMessages(f *ui.Frame, r cell.Rect) {
	tw := r.W - 7
	total := 0
	for _, m := range d.msgs {
		total += d.msgHeight(f, m, tw)
	}
	if !d.waitFrom.IsZero() {
		total += 2
	}
	d.sc.Content = total
	d.drawn, d.tools = d.drawn[:0], d.tools[:0]
	d.sc.Draw(f, r, func(f *ui.Frame, v cell.Rect, first int) {
		prev := f.Cut(v)
		defer f.Restore(prev)
		y := v.Y - first
		for i, m := range d.msgs {
			h := d.msgHeight(f, m, tw)
			if y+h > v.Y && y < v.Y+v.H {
				d.drawMessage(f, v.X, y, v.W, tw, i, m)
				d.drawn = append(d.drawn, m)
			}
			y += h
		}
		if !d.waitFrom.IsZero() && y < v.Y+v.H {
			kit.Spinner(f, v.X+5, y, d.waitFrom, ui.Info)
			f.Text(v.X+7, y, "Ada is writing", f.Style(ui.TextMuted, 0), v.W-7)
		}
	})
}

func (d *chatDemo) drawMessage(f *ui.Frame, x, y, w, tw, i int, m *message) {
	kit.Avatar(f, x, y, m.who)
	n := f.Text(x+5, y, m.who, f.Style(chatName, 0), w-5)
	f.Text(x+6+n, y, m.at, f.Style(ui.TextFaint, 0), 8)
	bh := m.doc.Height(f, tw)
	m.doc.Draw(f, cell.Rect{X: x + 5, Y: y + 1, W: tw, H: bh})
	if m.tool == nil || m.streaming(d.now) {
		return
	}
	ly := y + 2 + bh
	t := m.tool
	id := hit.Key("gallery.chat.tool").Sub(i)
	bw := ui.Width(t.title)
	for _, l := range t.out {
		bw = max(bw, ui.Width(l))
	}
	bw = min(tw, bw+8)
	box := cell.Rect{X: x + 5, Y: ly, W: bw, H: 1}
	slot := chatTool
	if f.Hovered(id) {
		slot = chatToolOver
	}
	f.Fill(box, f.Style(slot, 0))
	f.Region(hit.Region{Rect: box, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer})
	d.tools = append(d.tools, toolHit{r: box.Intersect(f.ClipRect()), t: t})
	f.Set(box.X+1, ly, '✓', f.Style(chatOk, 0))
	f.TextCut(box.X+3, ly, t.title, f.Style(slot, 0), box.W-6)
	arrow := '▸'
	if t.open {
		arrow = '▾'
	}
	f.Set(box.X+box.W-2, ly, arrow, f.Style(slot, 0))
	if !t.open {
		return
	}
	for k, l := range t.out {
		row := cell.Rect{X: box.X, Y: ly + 1 + k, W: bw, H: 1}
		f.Fill(row, f.Style(chatToolOut, 0))
		f.TextCut(row.X+3, row.Y, l, f.Style(chatToolOut, 0), row.W-4)
	}
}
