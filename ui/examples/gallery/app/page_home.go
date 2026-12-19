package app

import (
	"strconv"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/chart"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "home", Order: -100, New: func() Demo { return &homeDemo{focus: -1} }, App: true, Icon: 0xf015, Label: "Home"})
}

var (
	homeMark = [3]ui.Slot{
		ui.DefineSlot("gallery.home.mark.a", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent}),
		ui.DefineSlot("gallery.home.mark.b", ui.Spec{Bg: ui.Fill, Fg: ui.Faint}),
		ui.DefineSlot("gallery.home.mark.c", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Info}),
	}
	homeIcon  = ui.DefineSlot("gallery.home.icon", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	homeOpen  = ui.DefineSlot("gallery.home.open", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	homeTitle = ui.DefineSlot("gallery.home.title", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	homeBody  = ui.DefineSlot("gallery.home.body", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
)

var homeFont = map[rune][7]string{
	't': {"..#..", "..#..", "#####", "..#..", "..#..", "..#..", "...##"},
	'u': {".....", ".....", "#...#", "#...#", "#...#", "#..##", ".##.#"},
	'i': {"..#..", ".....", ".##..", "..#..", "..#..", "..#..", ".###."},
	'o': {".....", ".....", ".###.", "#...#", "#...#", "#...#", ".###."},
	's': {".....", ".....", ".####", "#....", ".###.", "....#", "####."},
	'/': {"....#", "...#.", "...#.", "..#..", ".#...", ".#...", "#...."},
}

const homeWord = "tuios/ui"

type homeApp struct {
	page, title, body string
	icon              rune
}

var homeApps = []homeApp{
	{"monitor", "System monitor", "Live charts, meters and a sortable process table.", 0xf0e4},
	{"music", "Music player", "A scrubber, a level meter and a queue you can drag.", 0xf001},
	{"board", "Task board", "Drag cards between columns with the mouse or the keys.", 0xf0db},
	{"chat", "Chat", "A composer, streamed replies and a message list.", 0xf086},
	{"settings", "Settings", "Every form part. Changes restyle the gallery live.", 0xf013},
	{"motion", "Motion", "Springs, eases and presence, with reduced motion.", 0xf04b},
}

type homeDemo struct {
	m       *Model
	start   time.Time
	focus   int
	cards   []cell.Rect
	at      []cell.Rect
	chips   []cell.Rect
	widths  []int
	spark   [6][96]float64
	sparkOK bool
}

func (d *homeDemo) attach(m *Model) { d.m = m }

func (d *homeDemo) open(i int) {
	if d.m != nil && i >= 0 && i < len(homeApps) {
		d.m.GoName(homeApps[i].page)
	}
}

func (d *homeDemo) Update(ev ui.Event) ui.Action {
	switch {
	case ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && ev.Mouse.Button == ui.Left:
		for i, c := range d.at {
			if inRect(c, ev.Mouse.X, ev.Mouse.Y) {
				d.open(i)
				return ui.Action{Kind: ui.Handled}
			}
		}
		for i, c := range d.chips {
			if inRect(c, ev.Mouse.X, ev.Mouse.Y) && d.m != nil {
				d.m.GoName(d.partName(i))
				return ui.Action{Kind: ui.Handled}
			}
		}
	case ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion:
		d.focus = -1
		for i, c := range d.at {
			if inRect(c, ev.Mouse.X, ev.Mouse.Y) {
				d.focus = i
			}
		}
	case ev.Is("right", "l"):
		d.focus = min(d.focus+1, len(homeApps)-1)
	case ev.Is("left", "h"):
		d.focus = max(d.focus-1, 0)
	case ev.Is("down", "j"):
		d.focus = min(d.focus+3, len(homeApps)-1)
	case ev.Is("up", "k"):
		d.focus = max(d.focus-3, 0)
	case ev.Is("enter", "space"):
		d.open(max(d.focus, 0))
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func (d *homeDemo) partName(i int) string {
	for _, p := range pages {
		if p.App {
			continue
		}
		if i == 0 {
			return p.Name
		}
		i--
	}
	return ""
}

func (d *homeDemo) reveal(f *ui.Frame, delay, dur time.Duration) float64 {
	if f.Motion == motion.Off || f.Now.Equal(ShotTime) {
		return 1
	}
	tw := motion.Tween{From: 0, To: 1, Start: d.start.Add(delay), Dur: dur, Ease: motion.OutCubic}
	if at, ok := tw.Next(f.Now); ok {
		f.Wake(at)
	}
	return tw.At(f.Now)
}

func (d *homeDemo) Draw(f *ui.Frame, r cell.Rect) {
	if d.start.IsZero() {
		d.start = f.Now
	}
	if !d.sparkOK {
		for i := range d.spark {
			for k := range d.spark[i] {
				d.spark[i][k] = 0.2 + wave(float64(i)*2.3, float64(k)*0.45)
			}
		}
		d.sparkOK = true
	}
	in := layout.Inset(r, 1, 3, 0, 3)
	if in.W < 30 || in.H < 8 {
		return
	}
	y := in.Y
	y = d.drawHero(f, cell.Rect{X: in.X, Y: y, W: in.W, H: in.H})
	y++
	rest := cell.Rect{X: in.X, Y: y, W: in.W, H: in.Y + in.H - y}
	partsH := 4
	cardsH := rest.H - partsH - 1
	if _, rows, h := cardGrid(cell.Rect{W: rest.W, H: cardsH}); cardsH >= 8 && rows*(h+2)-2 < cardsH {
		used := rows*(h+2) - 2
		spare := cardsH - used
		rest.Y += min(spare/2, 1)
		cardsH = used
	}
	if cardsH >= 8 {
		d.drawCards(f, cell.Rect{X: rest.X, Y: rest.Y, W: rest.W, H: cardsH})
		d.drawParts(f, cell.Rect{X: rest.X, Y: rest.Y + cardsH + 1, W: rest.W, H: partsH})
	} else {
		d.drawCards(f, rest)
	}
}

func (d *homeDemo) drawHero(f *ui.Frame, r cell.Rect) int {
	scale := 2
	markW := len(homeWord)*12 - 2
	if r.W < markW+40 || r.H < 24 {
		scale, markW = 1, len(homeWord)*6-1
	}
	big := r.W >= markW+30 && r.H >= 14
	markH := 7
	if scale == 1 {
		markH = 4
	}
	x := r.X
	if big {
		k := d.reveal(f, 0, 650*time.Millisecond)
		limit := r.X + int(float64(markW)*k+0.5)
		part := 0
		for _, c := range homeWord {
			g := homeFont[c]
			if c == '/' {
				part = 1
			} else if part == 1 {
				part = 2
			}
			st := f.Style(homeMark[part], 0)
			for col := range 5 {
				if scale == 2 {
					cx := x + col*2
					if cx >= limit {
						continue
					}
					for row := range 7 {
						if g[row][col] == '#' {
							f.Set(cx, r.Y+row, '█', st)
							f.Set(cx+1, r.Y+row, '█', st)
						}
					}
					continue
				}
				cx := x + col
				if cx >= limit {
					continue
				}
				for row := 0; row < 7; row += 2 {
					top := g[row][col] == '#'
					bot := row+1 < 7 && g[row+1][col] == '#'
					switch {
					case top && bot:
						f.Set(cx, r.Y+row/2, '█', st)
					case top:
						f.Set(cx, r.Y+row/2, '▀', st)
					case bot:
						f.Set(cx, r.Y+row/2, '▄', st)
					}
				}
			}
			x += 5*scale + scale
		}
		x += 4
	}
	k := d.reveal(f, 250*time.Millisecond, 450*time.Millisecond)
	ty := r.Y
	if big {
		ty = r.Y + max((markH-5)/2, 0)
	}
	if !big {
		f.Text(x, ty, "tuios/ui", f.Style(homeTitle, 0), r.W)
		ty++
	}
	lines := [...]string{"Parts for terminal apps in Go.", "One theme for every colour depth. Motion that respects the person."}
	for i, l := range lines {
		slot := homeBody
		if i == 0 {
			slot = homeTitle
		}
		f.TextCut(x, ty+i, l, f.Style(slot, 0), r.X+r.W-x)
	}
	cy := ty + len(lines) + 1
	cx := x
	for i, c := range d.chipsText() {
		if cx+kit.BadgeWidth(f, c) > r.X+r.W {
			break
		}
		cx += kit.Badge(f, cx, cy, c, [...]ui.Tone{ui.Accent, ui.Info, ui.Success, ui.Neutral}[i%4]) + 1
	}
	if k < 1 {
		f.Fade(cell.Rect{X: x, Y: ty, W: r.X + r.W - x, H: cy - ty + 1}, k)
	}
	if big {
		return max(r.Y+markH+1, cy+2)
	}
	return cy + 2
}

func (d *homeDemo) chipsText() [4]string {
	n := 0
	for _, p := range pages {
		if !p.App {
			n++
		}
	}
	ft := "frame time"
	if d.m != nil && d.m.FrameTime() > 0 {
		ft = "frame " + strconv.FormatFloat(float64(d.m.FrameTime().Microseconds())/1000, 'f', 2, 64) + " ms"
	}
	return [4]string{strconv.Itoa(n) + " part pages", strconv.Itoa(len(themes)) + " themes", strconv.Itoa(len(Depths)) + " colour depths", ft}
}

const homeCardMax = 19

func cardGrid(r cell.Rect) (cols, rows, h int) {
	cols = 3
	if r.W < 90 {
		cols = 2
	}
	if r.W < 50 {
		cols = 1
	}
	rows = (len(homeApps) + cols - 1) / cols
	h = min(max((r.H-2*(rows-1))/rows, 5), homeCardMax)
	return cols, rows, h
}

func (d *homeDemo) drawCards(f *ui.Frame, r cell.Rect) {
	cols, _, h := cardGrid(r)
	d.cards = layout.Grid(cell.Rect{X: r.X, Y: r.Y, W: r.W, H: h}, 2, 20, cols, d.cards)
	d.at = d.at[:0]
	for i, a := range homeApps {
		col, row := i%len(d.cards), i/len(d.cards)
		c := d.cards[col]
		c.Y, c.H = r.Y+row*(h+2), h
		if c.Y+c.H > r.Y+r.H {
			d.at = append(d.at, cell.Rect{})
			continue
		}
		k := d.reveal(f, time.Duration(120+i*70)*time.Millisecond, 380*time.Millisecond)
		if k <= 0 {
			d.at = append(d.at, cell.Rect{})
			continue
		}
		if f.Motion == motion.Full && k < 1 {
			c.Y += int((1 - k) * 2)
		}
		d.at = append(d.at, c)
		d.drawCard(f, c, i, a, i == d.focus)
		if k < 1 {
			f.Fade(cell.Rect{X: c.X, Y: c.Y - 1, W: c.W, H: c.H + 2}, k)
		}
	}
}

func (d *homeDemo) drawCard(f *ui.Frame, c cell.Rect, i int, a homeApp, on bool) {
	var st token.State
	if on {
		st = token.Hover
	}
	f.LipsIn(c, token.Surface, st)
	prev := f.On(token.Surface, st)
	f.FillSlot(c, ui.Surface, st)
	id := hit.Key("gallery.home.card").Sub(i)
	f.Region(hit.Region{Rect: c, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
	f.Set(c.X+2, c.Y+1, a.icon, f.Style(homeIcon, st))
	f.TextCut(c.X+5, c.Y+1, a.title, f.Style(homeTitle, st), c.W-8)
	if on {
		f.TextR(c.X+c.W-2, c.Y+1, "open ↵", f.Style(homeOpen, st))
	}
	f.TextCut(c.X+2, c.Y+2, a.body, f.Style(homeBody, st), c.W-4)
	pv := cell.Rect{X: c.X + 2, Y: c.Y + 4, W: c.W - 4, H: c.H - 5}
	if pv.H > 0 && pv.W > 4 {
		d.preview(f, pv, i, st)
	}
	f.Restore(prev)
}

func (d *homeDemo) preview(f *ui.Frame, r cell.Rect, i int, st token.State) {
	muted, ink := f.Style(homeBody, st), f.Style(ui.TextInk, st)
	switch homeApps[i].page {
	case "monitor":
		names := [...]string{"cpu", "mem", "net", "disk", "gpu", "swap"}
		tones := [...]ui.Tone{ui.Info, ui.Accent, ui.Success, ui.Warning, ui.Info, ui.Accent}
		for k := range min(r.H, len(names)) {
			f.Text(r.X, r.Y+k, names[k], muted, 5)
			chart.Sparkline(f, r.X+5, r.Y+k, r.W-5, d.spark[k][:], tones[k])
		}
	case "music":
		levels := " ▁▂▃▄▅▆▇█"
		lv := []rune(levels)
		h := max(r.H-2, 1)
		for x := 0; x < r.W; x += 2 {
			v := wave(float64(x)*0.37, float64(x)*0.21) * float64(h*8)
			for row := range h {
				n := int(v) - (h-1-row)*8
				if n <= 0 {
					continue
				}
				f.Set(r.X+x, r.Y+row, lv[min(n, 8)], f.Style(homeIcon, st))
			}
		}
		if r.H >= 3 {
			y := r.Y + r.H - 1
			f.Text(r.X, y, "1:24", muted, 4)
			f.TextR(r.X+r.W, y, "3:52", muted)
			kit.Progress(f, r.X+5, y, r.W-10, 0.37, ui.Accent)
		}
	case "board":
		w := (r.W - 4) / 3
		heads := [...]string{"To do", "Doing", "Done"}
		items := [...][]string{{"Fix the focus ring", "Theme picker"}, {"Exit motion"}, {"Toast glide", "Palette hover"}}
		for col := range 3 {
			x := r.X + col*(w+2)
			f.TextCut(x, r.Y, heads[col], muted, w)
			for k, it := range items[col] {
				y := r.Y + 1 + k*2
				if y >= r.Y+r.H {
					break
				}
				f.Fill(cell.Rect{X: x, Y: y, W: w, H: 1}, f.StyleOn(ui.Surface, token.Raised, 0))
				f.TextCut(x+1, y, it, f.StyleOn(ui.TextInk, token.Raised, 0), w-2)
			}
		}
	case "chat":
		msgs := [...]struct {
			s   string
			you bool
		}{{"Can you fix the focus ring?", true}, {"On it. Two files change.", false}, {"Ship it when the tests pass.", true}, {"Done. All green.", false}}
		for k, m := range msgs {
			y := r.Y + k
			if y >= r.Y+r.H {
				break
			}
			if m.you {
				w := kit.BadgeWidth(f, m.s)
				kit.Badge(f, r.X+r.W-w, y, m.s, ui.Accent)
			} else {
				kit.Badge(f, r.X, y, m.s, ui.Neutral)
			}
		}
	case "settings":
		rows := [...]struct {
			s  string
			on bool
		}{{"Follow the terminal theme", true}, {"Reduce motion", false}, {"Show key hints", true}, {"Sound on finish", false}}
		for k, row := range rows {
			if k >= r.H {
				break
			}
			kit.Switch(f, r.X, r.Y+k, row.s, row.on, st)
		}
	case "motion":
		for x := range r.W {
			t := float64(x) / float64(max(r.W-1, 1))
			for e, ease := range [...]motion.Ease{motion.InOutCubic, motion.OutCubic} {
				v := ease.At(t)
				y := r.Y + r.H - 1 - int(v*float64(r.H-1)+0.5)
				g, slot := '•', homeIcon
				if e == 1 {
					g, slot = '·', homeBody
				}
				f.Set(r.X+x, y, g, f.Style(slot, st))
			}
		}
		_ = ink
	}
}

func (d *homeDemo) drawParts(f *ui.Frame, r cell.Rect) {
	f.Text(r.X, r.Y, "Every part", f.Style(homeTitle, 0), 20)
	f.TextR(r.X+r.W, r.Y, "click a part, or press ctrl k", f.Style(ui.TextFaint, 0))
	d.widths = d.widths[:0]
	for _, p := range pages {
		if !p.App {
			d.widths = append(d.widths, kit.BadgeWidth(f, p.Name))
		}
	}
	d.chips = d.chips[:0]
	n := 0
	flow(r.X, r.Y+2, r.W, 1, 0, d.widths, func(i, x, y int) {
		if y >= r.Y+r.H {
			d.chips = append(d.chips, cell.Rect{})
			return
		}
		name := d.partName(i)
		kit.Badge(f, x, y, name, ui.Neutral)
		d.chips = append(d.chips, cell.Rect{X: x, Y: y, W: d.widths[i], H: 1})
		f.Region(hit.Region{Rect: d.chips[len(d.chips)-1], ID: hit.Key("gallery.home.part").Sub(i), Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		n++
	})
}
