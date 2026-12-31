package kit

import (
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/layout/anchor"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	tourRing  = ui.DefineSlot("tour.ring", ui.Spec{Fg: ui.Text, Bg: ui.Default, Tone: ui.Accent, Attrs: cell.Bold})
	tourTitle = ui.DefineSlot("tour.title", ui.Spec{Fg: ui.Ink, Bg: ui.Fill, Attrs: cell.Bold})
	tourText  = ui.DefineSlot("tour.text", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	tourSkip  = ui.DefineSlot("tour.skip", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	tourOn    = ui.DefineSlot("tour.dot.on", ui.Spec{Fg: ui.Mark, Bg: ui.Fill, Tone: ui.Accent})
	tourOff   = ui.DefineSlot("tour.dot", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	tourDid   = ui.DefineSlot("tour.did", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Success, Attrs: cell.Bold})
)

const (
	tourWidth  = 48
	tourStripW = 60
	tourStripH = 18
	tourNarrow = 36
	tourMinW   = 30
	tourMinH   = 10
	tourHold   = 700 * time.Millisecond
)

const (
	tourIDNext = iota
	tourIDBack
	tourIDSkip
	tourIDAction
	tourIDDot
)

// TourStep is one stop of a Tour.
type TourStep struct {
	// Title is the bold first line.
	Title string
	// Text is one sentence. A part in backticks is a key, and draws as one.
	Text string
	// Target is the part of the screen the step is about. It stays bright and
	// gets a bright border on its outermost cells. Text on that border, such
	// as the title of a pane, stays. Set it before each Draw, so the light
	// follows a part that moves. An empty Target puts the card in the middle.
	Target cell.Rect
	// Around puts the border around Target instead of on it, for a part with
	// no border of its own, such as a button or a bar.
	Around bool
	// Wait marks a step the person does. Keys the tour has no use for, and
	// the mouse on the target, go to the app. Call Did when it happened. Next
	// still goes on, for a person who only reads.
	Wait bool
	// Hold is how long the check stays after Did, for a step with something
	// new to read. Zero means 700 ms.
	Hold time.Duration
	// Action is the label of one more button, and ActionKey its key.
	Action, ActionKey string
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
	text       string
	textW      int
	chips      bool
	lines      [][]tourBit
	fd         fader
	target     cell.Rect
	arrow      rune
	arrowX     int
	arrowY     int
	arrowReady bool
	spot       tourSpot
	placed     cell.Rect
}

type tourBit struct {
	s   string
	key bool
	gap bool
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
		case ev.Is("enter", "right", "tab"):
			return t.next()
		case ev.Is("left", "shift+tab"):
			return t.back()
		case s.Action != "" && ev.Is(s.ActionKey):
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
	strip := screen.W < tourStripW || screen.H < tourStripH
	t.lit.aim(f, t.target, snap)
	t.card.aim(f, t.place(f, screen, strip), snap)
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
	t.ring(f, screen, lit, t.lit.still(f.Now))
	if still && t.arrowReady {
		st := f.Buf.Tab.StyleOf(f.Style(tourRing, 0))
		st.Bg = f.Buf.Tab.StyleOf(f.Buf.At(t.arrowX, t.arrowY).Style).Bg
		f.Set(t.arrowX, t.arrowY, t.arrow, f.Buf.Tab.Style(st))
	}
	t.drawCard(f, card, s, strip)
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

type tourSpot struct {
	screen, target cell.Rect
	text           string
	width, ex, ey  int
	chips, ascii   bool
}

func (t *Tour) place(f *ui.Frame, screen cell.Rect, strip bool) cell.Rect {
	ex, ey := t.edge(f)
	spot := tourSpot{screen: screen, target: t.target, text: t.step().Text, width: t.Width, ex: ex, ey: ey,
		chips: HintLookOf(f) == ChipKeys, ascii: f.Glyph == &ui.ASCIIGlyphs}
	if t.lines == nil || spot != t.spot {
		t.spot = spot
		t.placed = t.fit(f, screen, strip, ex, ey)
	}
	return t.placed
}

func (t *Tour) fit(f *ui.Frame, screen cell.Rect, strip bool, ex, ey int) cell.Rect {
	t.arrowReady = false
	if strip {
		w := screen.W - 2*ex
		t.wrap(f, w-4)
		r := cell.Rect{X: screen.X + ex, W: w, H: len(t.lines) + 2}
		low, high := screen.Y+screen.H-r.H-ey, screen.Y+ey
		r.Y = low
		lower := r.Intersect(t.target)
		upper := cell.Rect{X: r.X, Y: high, W: r.W, H: r.H}.Intersect(t.target)
		if max(upper.H, 0) < max(lower.H, 0) {
			r.Y = high
		}
		return r
	}
	w := t.Width
	if w == 0 {
		w = tourWidth
	}
	w = min(w, screen.W-2*ex-2)
	t.wrap(f, w-6)
	ow, oh := w+2*ex, len(t.lines)+5+2*ey
	inner := func(r cell.Rect) cell.Rect {
		return cell.Rect{X: r.X + ex, Y: r.Y + ey, W: r.W - 2*ex, H: r.H - 2*ey}
	}
	middle := cell.Rect{X: screen.X + (screen.W-ow)/2, Y: screen.Y + (screen.H-oh)/2, W: ow, H: oh}
	at := t.target.Intersect(screen)
	if at.Empty() {
		return inner(middle)
	}
	beside := anchor.Spec{Anchor: at, W: ow + 1, H: oh, Bounds: screen, Prefer: tourSides}
	r, p := anchor.Fit(beside, anchor.None{})
	over := anchor.Spec{Anchor: at, W: ow, H: oh, Bounds: screen, Prefer: tourRows}
	if !r.Intersect(at).Empty() || r.W > screen.W {
		r, p = anchor.Fit(over, anchor.None{})
	}
	room := max(at.X-screen.X, screen.X+screen.W-at.X-at.W) - 2
	if !r.Intersect(at).Empty() && room-2*ex >= tourNarrow {
		w = min(w, room-2*ex)
		t.wrap(f, w-6)
		ow, oh = w+2*ex, len(t.lines)+5+2*ey
		beside.W, beside.H = ow+1, oh
		r, p = anchor.Fit(beside, anchor.None{})
	}
	if !r.Intersect(at).Empty() {
		x, y := at.X+(at.W-ow)/2, at.Y+at.H-oh-2
		return inner(cell.Rect{X: max(min(x, screen.X+screen.W-ow), screen.X), Y: max(y, screen.Y), W: ow, H: oh})
	}
	marks := [4]rune{'▲', '▼', '◀', '▶'}
	if f.Glyph == &ui.ASCIIGlyphs {
		marks = [4]rune{'^', 'v', '<', '>'}
	}
	t.arrow, t.arrowReady = marks[p.Side], true
	mid := func(a, n, b, m int) int { return (max(a, b) + min(a+n, b+m) - 1) / 2 }
	switch p.Side {
	case anchor.Below, anchor.Above:
		t.arrowX, t.arrowY = mid(r.X+1, r.W-2, at.X, at.W), at.Y+at.H-1
		if p.Side == anchor.Above {
			t.arrowY = at.Y
		}
	default:
		t.arrowX, t.arrowY = at.X+at.W, mid(r.Y+1, r.H-2, at.Y, at.H)
		if p.Side == anchor.Left {
			t.arrowX = at.X - 1
		} else {
			r.X++
		}
		r.W--
	}
	return inner(r)
}

var (
	tourSides = []anchor.Place{
		{Side: anchor.Right, Align: anchor.Center}, {Side: anchor.Left, Align: anchor.Center},
		{Side: anchor.Right, Align: anchor.Start}, {Side: anchor.Left, Align: anchor.Start},
		{Side: anchor.Right, Align: anchor.End}, {Side: anchor.Left, Align: anchor.End},
	}
	tourRows = []anchor.Place{
		{Side: anchor.Below, Align: anchor.Center}, {Side: anchor.Above, Align: anchor.Center},
		{Side: anchor.Below, Align: anchor.Start}, {Side: anchor.Above, Align: anchor.Start},
		{Side: anchor.Below, Align: anchor.End}, {Side: anchor.Above, Align: anchor.End},
	}
)

func (t *Tour) ring(f *ui.Frame, screen, r cell.Rect, still bool) {
	if r.Empty() {
		return
	}
	g := [6]rune{'┏', '┓', '┗', '┛', '━', '┃'}
	if f.Glyph == &ui.ASCIIGlyphs {
		g = [6]rune{'+', '+', '+', '+', '-', '|'}
	}
	b, tab := f.Buf, f.Buf.Tab
	base := tab.StyleOf(f.Style(tourRing, 0))
	keep := still && !t.step().Around
	x1, y1 := r.X+r.W-1, r.Y+r.H-1
	set := func(x, y int, c rune, framed bool) {
		if !inside(screen, x, y) {
			return
		}
		was := b.At(x, y)
		if framed && !tourLine(f, was) {
			return
		}
		st := base
		st.Bg = tab.StyleOf(was.Style).Bg
		f.Set(x, y, c, tab.Style(st))
	}
	for _, y := range [2]int{r.Y, y1} {
		framed := false
		for x := r.X; keep && x <= x1; x++ {
			framed = framed || inside(screen, x, y) && tourLine(f, b.At(x, y))
		}
		for x := r.X + 1; x < x1; x++ {
			set(x, y, g[4], framed)
		}
		k := 0
		if y == y1 {
			k = 2
		}
		set(r.X, y, g[k], framed)
		set(x1, y, g[k+1], framed)
	}
	for y := r.Y + 1; y < y1; y++ {
		set(r.X, y, g[5], false)
		set(x1, y, g[5], false)
	}
}

func tourLine(f *ui.Frame, c cell.Cell) bool {
	if c.Flags != 0 {
		return false
	}
	r := rune(c.Rune)
	return r >= 0x2500 && r <= 0x259f || f.Glyph == &ui.ASCIIGlyphs && (r == '-' || r == '|' || r == '+')
}

func (t *Tour) wrap(f *ui.Frame, w int) {
	s := t.step().Text
	chips := HintLookOf(f) == ChipKeys
	if t.lines != nil && t.text == s && t.textW == w && t.chips == chips {
		return
	}
	t.text, t.textW, t.chips = s, w, chips
	t.lines = [][]tourBit{nil}
	x := 0
	for _, word := range tourWords(s) {
		n := 0
		for _, b := range word {
			n += t.bitWidth(b)
		}
		last := len(t.lines) - 1
		if x > 0 && x+1+n > w {
			t.lines, x = append(t.lines, nil), 0
			last++
		}
		if x > 0 {
			word[0].gap = true
			x++
		}
		t.lines[last] = append(t.lines[last], word...)
		x += n
	}
}

func (t *Tour) bitWidth(b tourBit) int {
	if b.key && t.chips {
		return KbdWidth(b.s)
	}
	return ui.Width(b.s)
}

func tourWords(s string) [][]tourBit {
	var out [][]tourBit
	var word []tourBit
	for i, part := range strings.Split(s, "`") {
		if i%2 == 1 {
			word = append(word, tourBit{s: part, key: true})
			continue
		}
		for j, piece := range strings.Split(part, " ") {
			if j > 0 && len(word) > 0 {
				out, word = append(out, word), nil
			}
			if piece != "" {
				word = append(word, tourBit{s: piece})
			}
		}
	}
	if len(word) > 0 {
		out = append(out, word)
	}
	return out
}

func (t *Tour) drawCard(f *ui.Frame, r cell.Rect, s *TourStep, strip bool) {
	clear(t.hits[:])
	t.dots = t.dots[:0]
	f.Region(hit.Region{Rect: r, ID: t.ID, Kind: hit.Area})
	prev := raise(f, r, false)
	f.Cut(r)
	pad, y := 3, r.Y+1
	if strip {
		pad, y = 2, r.Y
	}
	x, right := r.X+pad, r.X+r.W-pad
	sx := right + 2
	if t.At < len(t.Steps)-1 {
		sx = t.skip(f, right, y)
	}
	f.TextCut(x, y, s.Title, f.Style(tourTitle, 0), sx-x-2)
	for i, line := range t.lines {
		if y+1+i >= r.Y+r.H-1 {
			break
		}
		t.line(f, x, y+1+i, line)
	}
	fy := r.Y + r.H - 1
	if !strip {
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

func (t *Tour) line(f *ui.Frame, x, y int, line []tourBit) {
	for _, b := range line {
		if b.gap {
			x++
		}
		switch {
		case b.key && t.chips:
			x += Kbd(f, x, y, b.s)
		case b.key:
			x += f.Text(x, y, b.s, f.Style(slotHintKey, 0), 64)
		default:
			x += f.Text(x, y, b.s, f.Style(tourText, 0), 256)
		}
	}
}

func (t *Tour) footer(f *ui.Frame, x, right, y int, s *TourStep) {
	on, off := '●', '○'
	enter, left := "↵", "←"
	if f.Glyph == &ui.ASCIIGlyphs {
		on, off, enter, left = '*', 'o', "", ""
	}
	for i := range t.Steps {
		c, st := off, tourOff
		if i == t.At {
			c, st = on, tourOn
		}
		at := cell.Rect{X: x + 2*i, Y: y, W: 1, H: 1}
		f.Set(at.X, y, c, f.Style(st, 0))
		t.dots = append(t.dots, at)
		f.Region(hit.Region{Rect: at, ID: t.ID.Sub(tourIDDot + i), Kind: hit.Button, Cursor: hit.CursorPointer, Index: tourIDDot + i})
	}
	floor := x + 2*len(t.Steps) + 1
	if !t.did.IsZero() {
		f.TextR(right, y, "Done", f.Style(tourDid, 0))
		mark := '✓'
		if f.Glyph == &ui.ASCIIGlyphs {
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
	label, kind := "Next", Primary
	if t.At == len(t.Steps)-1 {
		label = "Done"
	}
	if s.Wait {
		kind = Secondary
	}
	put(tourIDNext, enter, label, kind)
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
