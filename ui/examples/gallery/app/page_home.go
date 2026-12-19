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
	rowH    []int
	boardW  int
	descW   int
	descN   int
	desc    [][]string
	board   [3][][]string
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
	in := layout.Inset(r, spaceY, spaceX+1, 0, spaceX+1)
	if in.W < 30 || in.H < 8 {
		return
	}
	// The page is the hero, the cards and the part chips, with homeGap
	// between them. Rows the page does not need go half above, half below.
	heroH := heroHeight(in)
	partsH := d.partsHeight(f, in.W)
	cardsH := in.H - heroH - partsH - 2*homeGap
	if cardsH < cardChrome(spaceY, 1)+1 {
		y := d.drawHero(f, in) + homeGap
		d.drawCards(f, cell.Rect{X: in.X, Y: y, W: in.W, H: in.Y + in.H - y})
		return
	}
	cr := cell.Rect{X: in.X, W: in.W, H: cardsH}
	gap, hs := d.cardRows(f, cr)
	used := -homeGap
	for _, h := range hs {
		used += h + homeGap
	}
	// Free rows go above the hero and below the chips, at most maxBand
	// each. The cards take the rest, shared out over the card rows.
	spare := cardsH - used
	band := min(spare/2, maxBand)
	for k, extra := 0, spare-2*band; extra > 0; k = (k + 1) % len(hs) {
		hs[k]++
		used++
		extra--
	}
	in.Y += band
	y := d.drawHero(f, in) + homeGap
	cr.Y, cr.H = y, used
	d.placeCards(f, cr, gap, hs)
	d.drawParts(f, cell.Rect{X: in.X, Y: y + used + homeGap, W: in.W, H: partsH})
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
	// The blurb is a title, a line, a gap and the chips. Beside the mark it
	// spans the mark, with the same padding above and below.
	ty := r.Y
	pad := 0
	if big {
		pad = max((markH-3-spaceY)/2, 0)
		ty = r.Y + pad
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
	cy := ty + len(lines) + spaceY
	if big {
		cy = max(cy, r.Y+markH-1-pad)
	}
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
		return max(r.Y+markH, cy+1)
	}
	return cy + 1
}

// heroHeight is the rows drawHero takes in r.
func heroHeight(r cell.Rect) int {
	if r.W >= len(homeWord)*12-2+40 && r.H >= 24 {
		return 7
	}
	if r.W >= len(homeWord)*6-1+30 && r.H >= 14 {
		return 4
	}
	return 4 + spaceY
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

// homeGap is the gap between the hero, the card rows and the part chips.
const homeGap = 2 * spaceY

// maxBand is the most free rows above the hero and below the chips.
const maxBand = 2 * spaceY

// A card has a padding row, its title, its description and a gap above
// the preview, and a padding row below it. The description takes one or
// two rows. The gap is two rows, or one row when the screen is short.
func cardHead(gap, desc int) int   { return spaceY + 1 + desc + gap }
func cardChrome(gap, desc int) int { return cardHead(gap, desc) + spaceY }

func cardGrid(r cell.Rect) (cols, rows int) {
	cols = 3
	if r.W < 90 {
		cols = 2
	}
	if r.W < 50 {
		cols = 1
	}
	return cols, (len(homeApps) + cols - 1) / cols
}

// cardRows sets the card columns and returns the gap above each preview
// and the height of each card row. A row is as tall as its tallest preview
// needs, within the room it has.
func (d *homeDemo) cardRows(f *ui.Frame, r cell.Rect) (gap int, hs []int) {
	cols, rows := cardGrid(r)
	d.cards = layout.Grid(cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, spaceX, 20, cols, d.cards)
	gap = 2 * spaceY
	cw := d.cards[0].W
	for _, c := range d.cards {
		cw = min(cw, c.W)
	}
	desc := d.descRows(cw - 2*spaceX)
	room := (r.H-(rows-1)*homeGap)/rows - cardChrome(gap, desc)
	if room < 6 {
		gap = spaceY
		room += spaceY
	}
	hs = d.rowH[:0]
	for row := range rows {
		need := 0
		for col := range cols {
			if i := row*cols + col; i < len(homeApps) {
				need = max(need, d.natural(f, i, d.cards[col].W-2*spaceX))
			}
		}
		if need == 0 {
			need = homeCardMax - cardChrome(gap, desc)
		}
		hs = append(hs, min(need, room)+cardChrome(gap, desc))
	}
	d.rowH = hs
	return gap, hs
}

func (d *homeDemo) drawCards(f *ui.Frame, r cell.Rect) {
	gap, hs := d.cardRows(f, r)
	d.placeCards(f, r, gap, hs)
}

// placeCards draws the cards in rows of the heights hs, from cardRows.
func (d *homeDemo) placeCards(f *ui.Frame, r cell.Rect, gap int, hs []int) {
	cols := len(d.cards)
	d.at = d.at[:0]
	y := r.Y
	for row, h := range hs {
		for col := range cols {
			i := row*cols + col
			if i >= len(homeApps) {
				break
			}
			c := d.cards[col]
			c.Y, c.H = y, h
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
			d.drawCard(f, c, i, gap, i == d.focus)
			if k < 1 {
				f.Fade(cell.Rect{X: c.X, Y: c.Y - 1, W: c.W, H: c.H + 2}, k)
			}
		}
		y += h + homeGap
	}
}

func (d *homeDemo) drawCard(f *ui.Frame, c cell.Rect, i, gap int, on bool) {
	a := homeApps[i]
	var st token.State
	if on {
		st = token.Hover
	}
	prev := f.On(token.Surface, st)
	f.FillSlot(c, ui.Surface, st)
	id := hit.Key("gallery.home.card").Sub(i)
	f.Region(hit.Region{Rect: c, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
	x, w := c.X+spaceX, c.W-2*spaceX
	f.Set(x, c.Y+spaceY, a.icon, f.Style(homeIcon, st))
	f.TextCut(x+3, c.Y+spaceY, a.title, f.Style(homeTitle, st), w-6)
	if on {
		f.TextR(x+w, c.Y+spaceY, "open ↵", f.Style(homeOpen, st))
	}
	desc, lines := d.descN, d.desc[i]
	for k := range desc {
		if k == desc-1 && len(lines) > desc {
			f.TextCut(x, c.Y+spaceY+1+k, lines[k]+" …", f.Style(homeBody, st), w)
			break
		}
		if k < len(lines) {
			f.TextCut(x, c.Y+spaceY+1+k, lines[k], f.Style(homeBody, st), w)
		}
	}
	pv := cell.Rect{X: x, Y: c.Y + cardHead(gap, desc), W: w, H: c.H - cardChrome(gap, desc)}
	// A preview of a fixed height sits in the middle of the rows it has.
	if n := d.natural(f, i, w); n > 0 && n < pv.H {
		pv.Y += (pv.H - n) / 2
		pv.H = n
	}
	if pv.H > 0 && pv.W > 4 {
		d.preview(f, pv, i, st)
	}
	f.Restore(prev)
}

var (
	homeMetrics = [...]string{"cpu", "mem", "net", "disk", "gpu", "swap"}
	homeChat    = [...]struct {
		s   string
		you bool
	}{{" Can you fix the focus ring? ", true}, {" On it. Two files change. ", false}, {" Ship it when the tests pass. ", true}, {" Done. All green. ", false}}
	homeSettings = [...]struct {
		s  string
		on bool
	}{{"Follow the terminal theme", true}, {"Reduce motion", false}, {"Show key hints", true}, {"Sound on finish", false}}
	homeBoardHeads = [...]string{"To do", "Doing", "Done"}
	homeBoardItems = [...][]string{{"Fix the focus ring", "Theme picker"}, {"Exit motion"}, {"Toast glide", "Palette hover"}}
)

// natural is the rows the preview of card i needs at w columns, or 0 for
// a preview that fills any height.
func (d *homeDemo) natural(f *ui.Frame, i, w int) int {
	switch homeApps[i].page {
	case "monitor":
		return len(homeMetrics)*(1+spaceY) - spaceY
	case "chat":
		return len(homeChat)*(1+spaceY) - spaceY
	case "settings":
		return len(homeSettings)*(1+spaceY) - spaceY
	case "board":
		n := 0
		for _, items := range d.boardLines(boardCol(w) - 2) {
			h := 1
			for _, lines := range items {
				h += spaceY + len(lines)
			}
			n = max(n, h)
		}
		return n
	}
	return 0
}

// boardLines is the board items wrapped at w columns. It keeps the last
// result, so a frame at an unchanged width allocates nothing.
func (d *homeDemo) boardLines(w int) *[3][][]string {
	if w != d.boardW {
		d.boardW = w
		for col, items := range homeBoardItems {
			d.board[col] = d.board[col][:0]
			for _, it := range items {
				d.board[col] = append(d.board[col], wrap(it, w))
			}
		}
	}
	return &d.board
}

func boardCol(w int) int { return (w - 2*spaceX) / 3 }

// descRows is the rows the card descriptions take at w columns: one, or
// two when one of them does not fit on one row. It keeps the wrapped lines
// of the last width, so a frame at an unchanged width allocates nothing.
func (d *homeDemo) descRows(w int) int {
	if w != d.descW {
		d.descW, d.descN = w, 1
		d.desc = d.desc[:0]
		for _, a := range homeApps {
			l := wrap(a.body, w)
			d.desc = append(d.desc, l)
			d.descN = max(d.descN, min(len(l), 2))
		}
	}
	return d.descN
}

func (d *homeDemo) preview(f *ui.Frame, r cell.Rect, i int, st token.State) {
	muted := f.Style(homeBody, st)
	switch homeApps[i].page {
	case "monitor":
		tones := [...]ui.Tone{ui.Info, ui.Accent, ui.Success, ui.Warning, ui.Info, ui.Accent}
		for k := range homeMetrics {
			y := r.Y + k*(1+spaceY)
			if y >= r.Y+r.H {
				break
			}
			f.Text(r.X, y, homeMetrics[k], muted, 5)
			chart.Sparkline(f, r.X+5, y, r.W-5, d.spark[k][:], tones[k])
		}
	case "music":
		lv := []rune(" ▁▂▃▄▅▆▇█")
		h := max(r.H-1-spaceY, 1)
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
		w := boardCol(r.W)
		board := d.boardLines(w - 2)
		ink := f.StyleOn(ui.TextInk, token.Raised, 0)
		for col := range homeBoardHeads {
			x := r.X + col*(w+spaceX)
			f.TextCut(x, r.Y, homeBoardHeads[col], muted, w)
			y := r.Y + 1
			for _, lines := range board[col] {
				y += spaceY
				n := min(len(lines), r.Y+r.H-y)
				if n <= 0 {
					break
				}
				f.Fill(cell.Rect{X: x, Y: y, W: w, H: n}, f.StyleOn(ui.Surface, token.Raised, 0))
				for k := range n {
					if k == n-1 && n < len(lines) {
						f.TextCut(x+1, y+k, lines[k]+" …", ink, w-2)
						continue
					}
					f.TextCut(x+1, y+k, lines[k], ink, w-2)
				}
				y += n
			}
		}
	case "chat":
		y := r.Y
		for k, m := range homeChat {
			if k > 0 && m.you != homeChat[k-1].you {
				y += spaceY
			}
			if y >= r.Y+r.H {
				break
			}
			s := m.s
			if m.you {
				kit.Badge(f, r.X+r.W-kit.BadgeWidth(f, s), y, s, ui.Accent)
			} else {
				kit.Badge(f, r.X, y, s, ui.Neutral)
			}
			y++
		}
	case "settings":
		step := 1 + spaceY
		if r.H < len(homeSettings)*step-spaceY {
			step = 1
		}
		for k, row := range homeSettings {
			if k*step >= r.H {
				break
			}
			kit.Switch(f, r.X, r.Y+k*step, row.s, row.on, st)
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
	}
}

func (d *homeDemo) partWidths(f *ui.Frame) []int {
	d.widths = d.widths[:0]
	for _, p := range pages {
		if !p.App {
			d.widths = append(d.widths, kit.BadgeWidth(f, p.Name))
		}
	}
	return d.widths
}

// partsHeight is the rows the part chips take at w columns: a title, a
// gap and the chip rows with a gap between them.
func (d *homeDemo) partsHeight(f *ui.Frame, w int) int {
	n := flow(0, 0, w, 1, spaceY, d.partWidths(f), func(int, int, int) {})
	return 1 + spaceY + n*(1+spaceY) - spaceY
}

func (d *homeDemo) drawParts(f *ui.Frame, r cell.Rect) {
	f.Text(r.X, r.Y, "Every part", f.Style(homeTitle, 0), 20)
	f.TextR(r.X+r.W, r.Y, "click a part, or press ctrl k", f.Style(ui.TextFaint, 0))
	widths := d.partWidths(f)
	d.chips = d.chips[:0]
	flow(r.X, r.Y+1+spaceY, r.W, 1, spaceY, widths, func(i, x, y int) {
		if y >= r.Y+r.H {
			d.chips = append(d.chips, cell.Rect{})
			return
		}
		kit.Badge(f, x, y, d.partName(i), ui.Neutral)
		d.chips = append(d.chips, cell.Rect{X: x, Y: y, W: widths[i], H: 1})
		f.Region(hit.Region{Rect: d.chips[len(d.chips)-1], ID: hit.Key("gallery.home.part").Sub(i), Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
	})
}
