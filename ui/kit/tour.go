package kit

import (
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	tourRing  = ui.DefineSlot("tour.ring", ui.Spec{Fg: ui.Text, Bg: ui.Default, Tone: ui.Accent, Attrs: cell.Bold})
	tourTitle = ui.DefineSlot("tour.title", ui.Spec{Fg: ui.Ink, Bg: ui.Fill, Attrs: cell.Bold})
	tourText  = ui.DefineSlot("tour.text", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	tourNote  = ui.DefineSlot("tour.note", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	tourSkip  = ui.DefineSlot("tour.skip", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	tourOn    = ui.DefineSlot("tour.dot.on", ui.Spec{Fg: ui.Mark, Bg: ui.Fill, Tone: ui.Accent})
	tourOff   = ui.DefineSlot("tour.dot", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	tourDid   = ui.DefineSlot("tour.did", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Success, Attrs: cell.Bold})
)

const (
	tourWidth    = 48
	tourStripW   = 60
	tourStripH   = 18
	tourStripMax = 84
	tourNarrow   = 36
	tourMinW     = 30
	tourMinH     = 10
	tourHold     = 700 * time.Millisecond
)

const (
	tourIDNext = iota
	tourIDBack
	tourIDSkip
	tourIDAction
	tourIDTry
	tourIDDot
)

// TourStep is one stop of a Tour.
type TourStep struct {
	// Title is the bold first line.
	Title string
	// Text is one sentence. A part in backticks is a key, and draws as one.
	Text string
	// Note is a quiet line under the text, such as how long the tour takes.
	Note string
	// Target is the part of the screen the step is about. It stays bright and
	// gets a bright border on its outermost cells. Text on that border, such
	// as the title of a pane, stays. Set it before each Draw, so the light
	// follows a part that moves. An empty Target puts the card in the middle.
	Target cell.Rect
	// Focus marks where the person acts when the target fills the screen.
	Focus cell.Rect
	// Around puts the border around Target instead of on it, for a part with
	// no border of its own, such as a button or a bar.
	Around bool
	// Panel marks a Target that floats over the screen with a ground of its
	// own, such as a dialog. It gets no border, and the card never goes on it.
	// With no room beside it the card is a strip at the edge of the screen.
	Panel bool
	// Wait marks a step the person does. Keys the tour has no use for, and
	// the mouse on the target, go to the app. Call Did when it happened. Next
	// still goes on, for a person who only reads.
	Wait bool
	// Hold is how long the check stays after Did, for a step with something
	// new to read. Zero means 700 ms.
	Hold time.Duration
	// Action is the label of one more button, and ActionKey its key.
	Action, ActionKey string
	// Try is a mouse button for the action the step waits for.
	Try string
	// Required makes Action the only way to complete this step. Esc still exits.
	Required bool
}

// Tour shows a person around the screen they look at. The screen stays and
// dims, one part stays bright, and a small card points at it. The light and
// the card glide from step to step. Nothing asks for a frame while a step
// stands still.
//
// Draw it last. The card never covers the target while there is room beside
// it. On a small screen the card is a strip along the edge. Use Fits to see
// whether a screen is too small for a tour.
type Tour struct {
	Overlay
	// ID is the hit id of the tour. Its buttons and dots take ids under it.
	ID hit.ID
	// Name names the tour in reports.
	Name  string
	Steps []TourStep
	// At is the current step.
	At int
	// Width is the outer width of the card. Zero means 48.
	Width int

	screen     cell.Rect
	lit, card  tourGlide
	hits       [tourIDDot]cell.Rect
	dots       []cell.Rect
	did        time.Time
	textW      int
	fd         fader
	target     cell.Rect
	arrow      rune
	arrowX     int
	arrowY     int
	arrowReady bool
	strip      bool
}

// Fits reports whether a screen of w by h cells has room for a tour.
func (t *Tour) Fits(w, h int) bool { return w >= tourMinW && h >= tourMinH }

// Waits reports whether the current step still waits for the person.
func (t *Tour) Waits() bool { return t.step().Wait && t.did.IsZero() }

// Rect is where the card drew last.
func (t *Tour) Rect() cell.Rect { return t.card.to }

// Start opens the tour at its first step.
func (t *Tour) Start(now time.Time) {
	t.At, t.did, t.lit, t.card = 0, time.Time{}, tourGlide{}, tourGlide{}
	t.open(now, motion.DialogSpan)
}

// Go moves to step i. A move in the middle of a glide turns from where the
// light is.
func (t *Tour) Go(i int) {
	t.At, t.did = max(min(i, len(t.Steps)-1), 0), time.Time{}
}

// Did marks the step the person did. The card shows a check, and Advance
// goes on after a short pause.
func (t *Tour) Did(now time.Time) {
	if t.did.IsZero() && t.At < len(t.Steps) && t.Steps[t.At].Wait {
		t.did = now
	}
}

// Advance goes on when the pause after Did is over, and reports what Update
// reports for Next. Call it before Draw.
func (t *Tour) Advance(now time.Time) ui.Action {
	if t.did.IsZero() || now.Sub(t.did) < t.hold() {
		return ui.Action{}
	}
	return t.next()
}

func (t *Tour) hold() time.Duration {
	if h := t.step().Hold; h > 0 {
		return h
	}
	return tourHold
}

func (t *Tour) next() ui.Action {
	if t.At >= len(t.Steps)-1 {
		return ui.Action{Kind: ui.Activate, Index: len(t.Steps)}
	}
	t.Go(t.At + 1)
	return ui.Action{Kind: ui.Select, Index: t.At}
}

func (t *Tour) back() ui.Action {
	if t.At == 0 {
		return ui.Action{Kind: ui.Handled}
	}
	t.Go(t.At - 1)
	return ui.Action{Kind: ui.Select, Index: t.At}
}

func (t *Tour) step() *TourStep {
	if t.At < 0 || t.At >= len(t.Steps) {
		return &TourStep{}
	}
	return &t.Steps[t.At]
}

// Update handles one event. Select says that the tour moved to step Index.
// Activate with Index len(Steps) says that the person finished it, and with
// a lower Index that they chose the Action of that step. Dismiss says that
// they skipped the rest. The caller closes the tour.
func (t *Tour) Update(ev ui.Event) ui.Action {
	if !t.IsOpen() || len(t.Steps) == 0 {
		return ui.Action{}
	}
	s := t.step()
	rest := ui.Action{Kind: ui.Handled}
	if t.Waits() {
		rest = ui.Action{}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		switch {
		case ev.Is("esc"):
			return ui.Action{Kind: ui.Dismiss}
		case s.Required:
			if t.Waits() && ev.Is(s.ActionKey) {
				return ui.Action{Kind: ui.Activate, Index: t.At, Text: s.Action}
			}
			return ui.Action{Kind: ui.Handled}
		case ev.Is("enter", "right", "tab"):
			return t.next()
		case ev.Is("left", "shift+tab"):
			return t.back()
		case s.ActionKey != "" && s.Action != "" && ev.Is(s.ActionKey):
			return ui.Action{Kind: ui.Activate, Index: t.At, Text: s.Action}
		}
		return rest
	case ui.MouseEvent:
		return t.mouse(ev.Mouse, s, rest)
	}
	return ui.Action{}
}

func (t *Tour) mouse(m ui.Mouse, s *TourStep, rest ui.Action) ui.Action {
	if m.Action == ui.Press && m.Button == ui.Left {
		for i, r := range t.hits {
			if !inside(r, m.X, m.Y) {
				continue
			}
			switch i {
			case tourIDNext:
				return t.next()
			case tourIDBack:
				return t.back()
			case tourIDSkip:
				return ui.Action{Kind: ui.Dismiss}
			case tourIDTry:
				return ui.Action{Kind: ui.Activate, Index: t.At, Text: s.Try}
			case tourIDAction:
				return ui.Action{Kind: ui.Activate, Index: t.At, Text: s.Action}
			}
		}
		for i, r := range t.dots {
			if inside(r, m.X, m.Y) {
				t.Go(i)
				return ui.Action{Kind: ui.Select, Index: i}
			}
		}
	}
	if m.Action == ui.Motion {
		return ui.Action{}
	}
	if inside(t.card.to, m.X, m.Y) || !inside(t.target, m.X, m.Y) {
		return ui.Action{Kind: ui.Handled}
	}
	return rest
}

type tourGlide struct {
	from, to cell.Rect
	tw       motion.Tween
	set      bool
}

func (g *tourGlide) aim(f *ui.Frame, to cell.Rect, snap bool) {
	if g.set && g.to == to {
		return
	}
	if !g.set || snap || f.Motion != motion.Full || g.to.Empty() || to.Empty() {
		*g = tourGlide{from: to, to: to, set: true}
		return
	}
	g.from = g.at(f.Now)
	g.to = to
	g.tw = motion.Tween{To: 1, Start: f.Now, Dur: motion.Slow, Ease: motion.OutCubic}
}

func (g *tourGlide) at(now time.Time) cell.Rect {
	if g.still(now) {
		return g.to
	}
	k := g.tw.At(now)
	mid := func(a, b int) int {
		v := float64(a) + float64(b-a)*k
		if v < 0 {
			return int(v - 0.5)
		}
		return int(v + 0.5)
	}
	x0, y0 := mid(g.from.X, g.to.X), mid(g.from.Y, g.to.Y)
	x1, y1 := mid(g.from.X+g.from.W, g.to.X+g.to.W), mid(g.from.Y+g.from.H, g.to.Y+g.to.H)
	return cell.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func (g *tourGlide) still(now time.Time) bool { return g.tw.Dur == 0 || g.tw.Done(now) }

// Caret is the first cell of the title on the card. An app puts the cursor
// there for a screen reader.
func (t *Tour) Caret() (x, y int) {
	if t.strip {
		return t.card.to.X + 2, t.card.to.Y
	}
	return t.card.to.X + 3, t.card.to.Y + 1
}

// Draw dims screen, lights the target of the current step and draws the
// card.
func (t *Tour) Draw(f *ui.Frame, screen cell.Rect) {
	if !t.Visible(f.Now) || len(t.Steps) == 0 || !t.Fits(screen.W, screen.H) {
		return
	}
	m := t.frame(f)
	s := t.step()
	snap := t.screen != screen
	t.screen = screen
	t.target = s.Target
	if s.Around && !t.target.Empty() {
		t.target = cell.Rect{X: s.Target.X - 1, Y: s.Target.Y - 1, W: s.Target.W + 2, H: s.Target.H + 2}
	}
	t.lit.aim(f, t.target, snap)
	t.card.aim(f, t.fit(f, screen), snap)
	for _, g := range []*tourGlide{&t.lit, &t.card} {
		if at, ok := g.tw.Next(f.Now); ok && !g.still(f.Now) {
			f.Wake(at)
		}
	}
	if !t.did.IsZero() {
		f.Wake(t.did.Add(t.hold()))
	}

	lit, card := t.lit.at(f.Now), t.card.at(f.Now)
	still := t.lit.still(f.Now) && t.card.still(f.Now)
	f.Dim(screen, lit, m.Alpha)
	f.Float()
	faded := t.fd.begin(f, screen, m.Alpha)
	if !s.Panel {
		t.ring(f, screen, lit, t.lit.still(f.Now))
	}
	if still && t.arrowReady {
		f.Set(t.arrowX, t.arrowY, t.arrow, f.Style(tourRing, 0))
	}
	t.drawCard(f, card, s)
	if faded {
		t.fd.end(f, m.Alpha)
	}
}

func (t *Tour) edge(f *ui.Frame) (x, y int) {
	if f.Flat() || f.Look.Framed() {
		return 1, 1
	}
	return 0, 1
}

func (t *Tour) edgeStrip(f *ui.Frame, screen cell.Rect, ex, ey int) cell.Rect {
	w := min(screen.W-2*ex, tourStripMax)
	t.strip = true
	r := cell.Rect{X: screen.X + (screen.W-w)/2, W: w, H: t.wrap(f, w-4) + 2}
	low, high := screen.Y+screen.H-r.H-ey, screen.Y+ey
	over := func(y int) int {
		return max(cell.Rect{X: r.X, Y: y - ey, W: r.W, H: r.H + 2*ey}.Intersect(t.target).H, 0)
	}
	r.Y = low
	if over(high) < over(low) {
		r.Y = high
	}
	return r
}

const (
	tourBelow = iota
	tourAbove
	tourRight
	tourLeft
)

func (t *Tour) fit(f *ui.Frame, screen cell.Rect) cell.Rect {
	ex, ey := t.edge(f)
	t.arrowReady, t.strip = false, false
	if screen.W < tourStripW || screen.H < tourStripH {
		return t.edgeStrip(f, screen, ex, ey)
	}
	gap := 0
	if t.step().Panel {
		gap = 1
	}
	w := t.Width
	if w == 0 {
		w = tourWidth
	}
	w = min(w, screen.W-2*ex-2)
	h := t.wrap(f, w-6) + 5
	at := t.target.Intersect(screen)
	if at.Empty() {
		return cell.Rect{X: screen.X + (screen.W-w)/2, Y: screen.Y + (screen.H-h)/2, W: w, H: h}
	}
	room := max(at.X-screen.X, screen.X+screen.W-at.X-at.W) - 2 - 2*ex
	for i, side := range [6]int{tourRight, tourLeft, tourBelow, tourAbove, tourRight, tourLeft} {
		if i == 4 {
			if room < tourNarrow {
				break
			}
			w = min(w, room)
			h = t.wrap(f, w-6) + 5
		}
		if r, ok := t.beside(f, at, screen, side, gap, w+2*ex, h+2*ey); ok {
			return cell.Rect{X: r.X + ex, Y: r.Y + ey, W: w, H: h}
		}
	}
	if gap > 0 {
		return t.edgeStrip(f, screen, ex, ey)
	}
	t.strip = true
	var best cell.Rect
	var covered, size, distance int
	focus := t.step().Focus.Intersect(at)
	if focus.Empty() {
		focus = cell.Rect{X: at.X, Y: at.Y, W: at.W, H: 1}
	}
	for w = max(tourMinW+2, ui.Width(t.step().Title)+16); w <= min(tourStripMax, screen.W-2*ex); w++ {
		h = t.wrap(f, w-4) + 2
		if h+2*ey > screen.H {
			continue
		}
		for _, y := range [2]int{screen.Y + screen.H - h - ey, screen.Y + ey} {
			for _, x := range [2]int{screen.X + screen.W - w - ex, screen.X + ex} {
				r := cell.Rect{X: x - ex, Y: y - ey, W: w + 2*ex, H: h + 2*ey}
				o := r.Intersect(at)
				dx, dy := 2*(x-focus.X)+w-focus.W, 2*(y-focus.Y)+h-focus.H
				overlap, area, away := max(0, o.W)*max(0, o.H), r.W*r.H, max(dx, -dx)+2*max(dy, -dy)
				if best.Empty() || overlap < covered || overlap == covered && (area < size || area == size && away > distance) {
					covered, size, distance = overlap, area, away
					best = cell.Rect{X: x, Y: y, W: w, H: h}
				}
			}
		}
	}
	if best.Empty() {
		return t.edgeStrip(f, screen, ex, ey)
	}
	t.textW = best.W - 4
	return best
}

func into(x, w, from, room int) int { return max(min(x, from+room-w), from) }

func (t *Tour) beside(f *ui.Frame, at, screen cell.Rect, side, gap, w, h int) (cell.Rect, bool) {
	r := cell.Rect{X: into(at.X+(at.W-w)/2, w, screen.X, screen.W), Y: into(at.Y+(at.H-h)/2, h, screen.Y, screen.H), W: w, H: h}
	x, y := (max(r.X+1, at.X)+min(r.X+w-1, at.X+at.W)-1)/2, (max(r.Y+1, at.Y)+min(r.Y+h-1, at.Y+at.H)-1)/2
	switch side {
	case tourBelow:
		y, r.Y = at.Y+at.H-1+gap, at.Y+at.H+gap
	case tourAbove:
		y, r.Y = at.Y-gap, at.Y-gap-h
	case tourRight:
		x, r.X = at.X+at.W, at.X+at.W+1
	case tourLeft:
		x, r.X = at.X-1, at.X-1-w
	}
	if r.Intersect(screen) != r {
		return r, false
	}
	marks := [4]rune{'▲', '▼', '◀', '▶'}
	if tourPlain(f) {
		marks = [4]rune{'^', 'v', '<', '>'}
	}
	t.arrow, t.arrowX, t.arrowY, t.arrowReady = marks[side], x, y, true
	return r, true
}

func (t *Tour) ring(f *ui.Frame, screen, r cell.Rect, still bool) {
	if r.Empty() {
		return
	}
	g := [6]rune{'┏', '┓', '┗', '┛', '━', '┃'}
	if tourPlain(f) {
		g = [6]rune{'+', '+', '+', '+', '-', '|'}
	}
	b, st := f.Buf, f.Style(tourRing, 0)
	keep := still && !t.step().Around
	x1, y1 := r.X+r.W-1, r.Y+r.H-1
	set := func(x, y int, c rune, framed bool) {
		if !inside(screen, x, y) {
			return
		}
		if framed && !tourLine(f, b.At(x, y)) {
			return
		}
		f.Set(x, y, c, st)
	}
	for _, y := range [2]int{r.Y, y1} {
		from, to := x1, r.X
		for x := r.X; keep && x <= x1; x++ {
			if inside(screen, x, y) && tourLine(f, b.At(x, y)) {
				from, to = min(from, x), x
			}
		}
		for x := r.X + 1; x < x1; x++ {
			set(x, y, g[4], x > from && x < to)
		}
		k := 0
		if y == y1 {
			k = 2
		}
		set(r.X, y, g[k], false)
		set(x1, y, g[k+1], false)
	}
	for y := r.Y + 1; y < y1; y++ {
		set(r.X, y, g[5], false)
		set(x1, y, g[5], false)
	}
}

func tourPlain(f *ui.Frame) bool { return f.Glyph.Dot < 0x80 }

func tourLine(f *ui.Frame, c cell.Cell) bool {
	if c.Flags != 0 {
		return false
	}
	r := rune(c.Rune)
	return r >= 0x2500 && r <= 0x259f || tourPlain(f) && (r == '-' || r == '|' || r == '+')
}

func (t *Tour) wrap(f *ui.Frame, w int) int {
	t.textW = w
	return t.body(f, 0, 0, 0)
}

func (t *Tour) body(f *ui.Frame, x, y, room int) int {
	s := t.step()
	n := t.flow(f, x, y, room, s.Text, f.Style(tourText, 0))
	if s.Note == "" {
		return n
	}
	if !t.strip {
		n++
	}
	return n + t.flow(f, x, y+n, room-n, s.Note, f.Style(tourNote, 0))
}

func (t *Tour) flow(f *ui.Frame, x, y, room int, s string, st uint16) int {
	col, lines := 0, 1
	for s != "" {
		end, key := 0, false
		for end < len(s) && (key || s[end] != ' ') {
			key = key != (s[end] == '`')
			end++
		}
		word := s[:end]
		s = strings.TrimLeft(s[end:], " ")
		n := t.word(f, 0, 0, word, st, false)
		if col > 0 && col+1+n > t.textW {
			col = 0
			lines++
		}
		if col > 0 {
			col++
		}
		if lines <= room {
			t.word(f, x+col, y+lines-1, word, st, true)
		}
		col += n
	}
	return lines
}

func (t *Tour) word(f *ui.Frame, x, y int, rest string, st uint16, draw bool) int {
	from, chips := x, HintLookOf(f) == ChipKeys
	for key := false; rest != ""; key = !key {
		s, ink := "", st
		s, rest, _ = strings.Cut(rest, "`")
		if key {
			ink = f.Style(slotHintKey, 0)
		}
		switch {
		case s == "":
		case key && chips && draw:
			x += Kbd(f, x, y, s)
		case key && chips:
			x += KbdWidth(s)
		case draw:
			x += f.Text(x, y, s, ink, 256)
		default:
			x += ui.Width(s)
		}
	}
	return x - from
}

func (t *Tour) drawCard(f *ui.Frame, r cell.Rect, s *TourStep) {
	clear(t.hits[:])
	t.dots = t.dots[:0]
	f.Region(hit.Region{Rect: r, ID: t.ID, Kind: hit.Area})
	prev := raise(f, r, false)
	f.Cut(r)
	pad, y := 3, r.Y+1
	if t.strip {
		pad, y = 2, r.Y
	}
	x, right := r.X+pad, r.X+r.W-pad
	sx := right + 2
	if t.At < len(t.Steps)-1 || s.Required {
		sx = t.skip(f, right, y)
	}
	f.TextCut(x, y, s.Title, f.Style(tourTitle, 0), sx-x-2)
	t.body(f, x, y+1, r.Y+r.H-2-y)
	fy := r.Y + r.H - 1
	if !t.strip {
		fy--
	}
	t.footer(f, x, right, fy, s)
	f.Restore(prev)
	t.report(f, r, s)
}

func (t *Tour) skip(f *ui.Frame, right, y int) int {
	look := HintLookOf(f)
	h := Hint{Key: "esc", Label: "Skip"}
	x := right - HintWidthAs(h, look)
	st := token.State(0)
	if f.Hovered(t.ID.Sub(tourIDSkip)) {
		st = token.Hover
	}
	if look == TextKeys {
		f.Text(x, y, h.Key, f.Style(slotHintKey, 0), 8)
	} else {
		Kbd(f, x, y, h.Key)
	}
	f.TextR(right, y, h.Label, f.Style(tourSkip, st))
	t.hot(f, tourIDSkip, cell.Rect{X: x, Y: y, W: right - x, H: 1})
	return x
}

func (t *Tour) hot(f *ui.Frame, i int, r cell.Rect) {
	t.hits[i] = r
	f.Region(hit.Region{Rect: r, ID: t.ID.Sub(i), Kind: hit.Button, Cursor: hit.CursorPointer, Focusable: true, Index: i})
}

func (t *Tour) footer(f *ui.Frame, x, right, y int, s *TourStep) {
	on, off := '●', '○'
	enter, left := "↵", "←"
	if tourPlain(f) {
		on, off, enter, left = '*', 'o', "", ""
	}
	spacing := 2
	if s.Try != "" && (right-x < 39 || s.Action != "") {
		spacing = 1
	}
	for i := range t.Steps {
		c, st := off, tourOff
		if i == t.At {
			c, st = on, tourOn
		}
		at := cell.Rect{X: x + spacing*i, Y: y, W: 1, H: 1}
		f.Set(at.X, y, c, f.Style(st, 0))
		if s.Required {
			continue
		}
		t.dots = append(t.dots, at)
		f.Region(hit.Region{Rect: at, ID: t.ID.Sub(tourIDDot + i), Kind: hit.Button, Cursor: hit.CursorPointer, Index: tourIDDot + i})
	}
	floor := x + spacing*len(t.Steps) + 1
	if !t.did.IsZero() {
		f.TextR(right, y, "Done", f.Style(tourDid, 0))
		mark := '✓'
		if tourPlain(f) {
			mark = 'x'
		}
		f.Set(right-6, y, mark, f.Style(tourDid, 0))
		return
	}
	put := func(i int, key, label string, kind ButtonKind) {
		w := ButtonKeyWidth(key, label)
		if right-w < floor {
			key = ""
			w = ButtonWidth(label)
		}
		if right-w < floor {
			return
		}
		st := token.State(0)
		if f.Hovered(t.ID.Sub(i)) {
			st = token.Hover
		}
		ButtonKey(f, right-w, y, key, label, kind, st)
		t.hot(f, i, cell.Rect{X: right - w, Y: y, W: w, H: 1})
		right -= w + 1
	}
	if s.Required {
		put(tourIDAction, s.ActionKey, s.Action, Primary)
		return
	}
	label, kind := "Next", Primary
	if t.At == len(t.Steps)-1 {
		label = "Done"
	}
	if s.Wait {
		kind = Secondary
	}
	if s.Try != "" && s.Action != "" {
		enter = ""
	}
	put(tourIDNext, enter, label, kind)
	if s.Try != "" {
		put(tourIDTry, "", s.Try, Secondary)
	}
	if s.Action != "" {
		put(tourIDAction, s.ActionKey, s.Action, Secondary)
	}
	if t.At > 0 {
		put(tourIDBack, left, "Back", Ghost)
	}
}

func (t *Tour) report(f *ui.Frame, r cell.Rect, s *TourStep) {
	if !f.Reporting() {
		return
	}
	f.Report(&ui.Node{ID: t.ID, Name: t.Name, Kind: "tour", Label: s.Title,
		Value: strings.ReplaceAll(s.Text, "`", ""), Rect: r, Total: len(t.Steps), Cursor: t.At})
}
