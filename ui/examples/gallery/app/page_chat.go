package app

import (
	"strings"
	"time"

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
	chatName = ui.DefineSlot("gallery.chat.name", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	chatCode = ui.DefineSlot("gallery.chat.code", ui.Spec{Bg: ui.Down, Fg: ui.Ink})
	chatKey  = ui.DefineSlot("gallery.chat.key", ui.Spec{Bg: ui.Down, Fg: ui.Text, Tone: ui.Accent})
	chatOk   = ui.DefineSlot("gallery.chat.ok", ui.Spec{Bg: ui.Down, Fg: ui.Text, Tone: ui.Success})
	chatTool = ui.DefineSlot("gallery.chat.tool", ui.Spec{Bg: ui.Down, Fg: ui.Muted})
	chatSel  = ui.DefineSlot("gallery.chat.sel", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
)

type message struct {
	lines []string
	wrapW int
	who   string
	at    string
	text  string
	code  []string
	tool  string
	start time.Time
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

var chatReplies = []message{
	{who: "Ada Kestrel", text: "Good call. I moved the exit into the shared presence, so every overlay gets it for free. Here is the part that matters:", code: []string{
		"if p.pending && now.After(p.start) {",
		"	p.start, p.pending = now, false",
		"}"}, tool: "go test ./ui/... passed in 4.1 s"},
	{who: "Ada Kestrel", text: "The board drags with the mouse and moves with shift and the arrows. The drop slot opens where the card will land, so you always see the result before you let go."},
	{who: "Ada Kestrel", text: "Measured at 200 by 60: the busiest page draws in well under 2 ms, and an idle gallery asks for no frames at all."},
}

func (m *message) wrapped(w int) []string {
	if m.wrapW != w || m.lines == nil {
		m.lines, m.wrapW = wrap(m.text, w), w
	}
	return m.lines
}

const chatRate = 60

type chatDemo struct {
	msgs     []message
	input    kit.Textarea
	reply    int
	waitFrom time.Time
	now      time.Time
	sel      int
	threads  []cell.Rect
	cols     []cell.Rect
	scroll   int
}

func newChatDemo() Demo {
	d := &chatDemo{}
	d.input = kit.Textarea{ID: hit.Key("gallery.chat.input"), Placeholder: "Write a message. Enter sends, shift+enter adds a line.", MinRows: 1, MaxRows: 5}
	d.msgs = []message{
		{who: "Lee Park", at: "09:41", text: "Morning. The gallery build on main is green again."},
		{who: "Ada Kestrel", at: "09:43", text: "Great. I will take the board page next: four columns, drag with the mouse, move with the keys."},
		{who: "Sam Ortiz", at: "09:58", text: "Can the toasts glide up when one closes? Now they jump and leave a gap for a frame."},
		{who: "Ada Kestrel", at: "10:00", text: "Yes. The slot now closes while the toast fades, so the rest move up in the same motion.", tool: "edit ui/kit/toast.go"},
		{who: "Sam Ortiz", at: "10:02", text: "The owner says dialogs do not animate when they close. Can you take a look?"},
		{who: "Ada Kestrel", at: "10:04", text: "Found it. Close got the clock of the last frame, which is seconds old in an idle app, so the exit was over before it was drawn.", tool: "read ui/motion/presence.go"},
		{who: "You", at: "10:05", text: "Nice. Fix it once in the shared code, not per part."},
	}
	return d
}

func (d *chatDemo) streaming() bool {
	if len(d.msgs) == 0 {
		return false
	}
	m := d.msgs[len(d.msgs)-1]
	return !m.start.IsZero() && d.now.Sub(m.start) < time.Duration(len(m.text)+1)*time.Second/chatRate
}

func (d *chatDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action == ui.Wheel {
			switch m.Button {
			case ui.WheelUp:
				d.scroll += 3
			case ui.WheelDown:
				d.scroll = max(d.scroll-3, 0)
			}
			return ui.Action{Kind: ui.Handled}
		}
		if m.Action == ui.Press {
			for i, r := range d.threads {
				if inRect(r, m.X, m.Y) {
					d.sel = i
					return ui.Action{Kind: ui.Handled}
				}
			}
		}
	}
	if ev.Is("tab", "shift+tab", "ctrl+t", "ctrl+d") {
		return ui.Action{}
	}
	if ev.Is("shift+enter", "alt+enter") {
		d.input.Update(ui.Key("ctrl+j"))
		return ui.Action{Kind: ui.Handled}
	}
	switch a := d.input.Update(ev); a.Kind {
	case ui.Activate:
		text := strings.TrimSpace(a.Text)
		if text == "" || d.streaming() {
			return ui.Action{Kind: ui.Handled}
		}
		d.msgs = append(d.msgs, message{who: "You", at: "now", text: text})
		d.input.Reset()
		d.waitFrom = d.now
		d.scroll = 0
		return ui.Action{Kind: ui.Handled}
	case ui.None:
		if ev.Kind == ui.KeyEvent && ev.Text != "" {
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	default:
		return ui.Action{Kind: ui.Handled}
	}
}

func (d *chatDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	if !d.waitFrom.IsZero() {
		if f.Now.Sub(d.waitFrom) >= 700*time.Millisecond {
			m := chatReplies[d.reply%len(chatReplies)]
			m.at, m.start = "now", f.Now
			d.msgs = append(d.msgs, m)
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
	d.cols = layout.Row(in, 2, []layout.Item{{Min: 26, Max: 30, Priority: 1}, {Min: 40, Grow: 1, Priority: 2}}, d.cols)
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
			kit.Badge(f, in.X+in.W-3, y, string(rune('0'+t.unread)), ui.Accent)
		}
	}
}

func (d *chatDemo) msgHeight(m *message, w int) int {
	if !m.start.IsZero() && d.now.Sub(m.start) < time.Duration(len(m.text))*time.Second/chatRate {
		shown := max(0, int(d.now.Sub(m.start).Seconds()*chatRate))
		rows, left := 0, shown
		for _, l := range m.wrapped(w) {
			if left <= 0 {
				break
			}
			rows++
			left -= len(l) + 1
		}
		return 2 + max(rows, 1)
	}
	h := 1 + len(m.wrapped(w))
	if len(m.code) > 0 {
		h += len(m.code) + 3
	}
	if m.tool != "" {
		h += 2
	}
	return h + 1
}

func (d *chatDemo) drawConversation(f *ui.Frame, r cell.Rect) {
	prev := kit.Card(f, r, token.Surface)
	defer f.Restore(prev)
	name := chatThreads[d.sel].name
	kit.Avatar(f, r.X+2, r.Y+1, name)
	f.Text(r.X+7, r.Y+1, name, f.Style(ui.TextStrong, 0), r.W-20)
	status, tone := "online", ui.Success
	if !d.waitFrom.IsZero() || d.streaming() {
		status, tone = "writing", ui.Info
	}
	sw := kit.BadgeWidth(f, status)
	kit.Badge(f, r.X+r.W-2-sw, r.Y+1, status, tone)
	ih := min(d.input.Rows(r.W-8), 5)
	box := cell.Rect{X: r.X + 2, Y: r.Y + r.H - ih - 2, W: r.W - 4, H: ih}
	list := cell.Rect{X: r.X + 2, Y: r.Y + 3, W: r.W - 4, H: box.Y - r.Y - 4}
	if d.sel == 0 {
		d.drawMessages(f, list)
	} else {
		f.Text(list.X, list.Y, "No messages in this thread yet.", f.Style(ui.TextFaint, 0), list.W)
	}
	f.Fill(cell.Rect{X: box.X - 1, Y: box.Y, W: box.W + 2, H: box.H}, f.Style(chatCode, 0))
	f.Lips(cell.Rect{X: box.X - 1, Y: box.Y, W: box.W + 2, H: box.H}, token.Sunken)
	d.input.Draw(f, cell.Rect{X: box.X + 1, Y: box.Y, W: box.W - 2, H: box.H}, token.Focused)
}

func (d *chatDemo) drawMessages(f *ui.Frame, r cell.Rect) {
	tw := r.W - 5
	y := r.Y + r.H + d.scroll
	if !d.waitFrom.IsZero() {
		y -= 2
		if y < r.Y+r.H {
			kit.Spinner(f, r.X+5, y, d.waitFrom, ui.Info)
			f.Text(r.X+7, y, "Ada is writing", f.Style(ui.TextMuted, 0), r.W-7)
		}
	}
	prev := f.Cut(r)
	defer f.Restore(prev)
	for i := len(d.msgs) - 1; i >= 0 && y > r.Y; i-- {
		m := &d.msgs[i]
		h := d.msgHeight(m, tw)
		y -= h
		if y >= r.Y+r.H {
			continue
		}
		d.drawMessage(f, r.X, y, r.W, tw, m)
	}
}

func (d *chatDemo) drawMessage(f *ui.Frame, x, y, w, tw int, m *message) {
	shown := len(m.text)
	if !m.start.IsZero() {
		shown = max(0, min(int(d.now.Sub(m.start).Seconds()*chatRate), shown))
	}
	kit.Avatar(f, x, y, m.who)
	n := f.Text(x+5, y, m.who, f.Style(chatName, 0), w-5)
	f.Text(x+6+n, y, m.at, f.Style(ui.TextFaint, 0), 8)
	ly := y + 1
	left := shown
	for _, l := range m.wrapped(tw) {
		if left <= 0 {
			break
		}
		part := l
		if len(part) > left {
			part = part[:left]
		}
		f.Text(x+5, ly, part, f.Style(ui.TextInk, 0), tw)
		left -= len(l) + 1
		ly++
	}
	if shown < len(m.text) {
		return
	}
	if len(m.code) > 0 {
		ly++
		box := cell.Rect{X: x + 5, Y: ly, W: tw, H: len(m.code) + 2}
		f.Fill(box, f.Style(chatCode, 0))
		f.Lips(box, token.Sunken)
		for k, l := range m.code {
			slot := chatCode
			if strings.HasPrefix(strings.TrimSpace(l), "if ") {
				slot = chatKey
			}
			f.TextCut(box.X+2, box.Y+1+k, strings.ReplaceAll(l, "\t", "    "), f.Style(slot, 0), box.W-4)
		}
		ly += box.H
	}
	if m.tool != "" {
		ly++
		box := cell.Rect{X: x + 5, Y: ly, W: min(tw, ui.Width(m.tool)+6), H: 1}
		f.Fill(box, f.Style(chatTool, 0))
		f.Set(box.X+1, ly, '✓', f.Style(chatOk, 0))
		f.TextCut(box.X+3, ly, m.tool, f.Style(chatTool, 0), box.W-4)
	}
}
