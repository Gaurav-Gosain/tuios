package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
)

var (
	toastTitle  = ui.DefineSlot("toast.title", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	toastBody   = ui.DefineSlot("toast.body", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	toastIcon   = ui.DefineSlot("toast.icon", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Info})
	toastClose  = ui.DefineSlot("toast.close", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	toastAction = ui.DefineSlot("toast.action", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
)

// Toast is one note in a Toasts stack.
type Toast struct {
	// Tone colours the icon: ui.Success, ui.Warning, ui.Danger or ui.Info.
	Tone ui.Tone
	// Icon is drawn in the tone before the title. Zero picks one from Tone.
	Icon rune
	// Title is the bold first line. Body is the muted second line.
	Title, Body string
	// Action is a label for the toast's action, such as "Open". ActionKey is
	// its key, drawn as a chip.
	Action, ActionKey string
	// For is how long the toast shows. Zero means 5 seconds. A negative
	// value keeps it until it is dismissed.
	For time.Duration
	// ID is the caller's id for the toast, returned in actions.
	ID int
}

// MaxToasts is the most toasts that show at once. More wait in the queue.
const MaxToasts = 3

type toastState struct {
	Toast
	p       motion.Presence
	until   time.Time
	left    time.Duration
	held    bool
	gone    bool
	fd      fader
	rect    cell.Rect
	closeAt cell.Rect
}

// Toasts is a stack of notes at the bottom right. At most MaxToasts show;
// the rest wait. A toast slides in from the edge and leaves when its time is
// up. The pointer over a toast holds its timer. A click on the toast runs
// its action, a click on the close mark dismisses it.
type Toasts struct {
	// ID is the hit id of the stack. Toasts take ids under it.
	ID hit.ID
	// Width is the width of a toast. Zero means 36.
	Width int

	list []toastState
	last time.Time
}

func (t *Toasts) dur(d time.Duration) time.Duration {
	if d == 0 {
		return 5 * time.Second
	}
	return d
}

// Push adds a toast at now. It shows at once when fewer than MaxToasts show.
func (t *Toasts) Push(now time.Time, n Toast) {
	t.last = now
	t.list = append(t.list, toastState{Toast: n, p: motion.Presence{Dur: motion.Fast, Ease: motion.OutCubic}})
	t.promote(now)
}

// Dismiss starts the exit of the toast with id.
func (t *Toasts) Dismiss(now time.Time, id int) {
	for i := range t.list {
		if t.list[i].ID == id && !t.list[i].gone {
			t.list[i].gone = true
			t.list[i].p.Hide(now)
		}
	}
	t.promote(now)
}

// Len is the number of toasts showing or waiting.
func (t *Toasts) Len() int { return len(t.list) }

func (t *Toasts) promote(now time.Time) {
	live := 0
	for i := range t.list {
		s := &t.list[i]
		if s.gone {
			continue
		}
		if s.until.IsZero() && !s.held {
			if live >= MaxToasts {
				continue
			}
			d := t.dur(s.For)
			if d < 0 {
				s.p.Show(now)
				s.until = now.Add(1<<62 - 1)
			} else {
				s.p.ShowFor(now, d)
				s.until = now.Add(d)
			}
		}
		live++
	}
}

func (t *Toasts) prune(now time.Time) {
	k := 0
	for i := range t.list {
		s := t.list[i]
		if !s.until.IsZero() && !s.held && !s.p.Visible(now) {
			continue
		}
		t.list[k] = s
		k++
	}
	clear(t.list[k:])
	t.list = t.list[:k]
	for i := range t.list {
		s := &t.list[i]
		if !s.gone && !s.held && !s.until.IsZero() && !now.Before(s.until) {
			s.gone = true
		}
	}
	t.promote(now)
}

func (t *Toasts) hold(i int, on bool) {
	s := &t.list[i]
	if s.held == on || s.gone || s.until.IsZero() {
		return
	}
	s.held = on
	if on {
		s.left = max(s.until.Sub(t.last), time.Second)
		s.p.Show(t.last)
		return
	}
	s.until = t.last.Add(s.left)
	s.p.ShowFor(t.last, s.left)
}

// Update handles one event. Activate carries the toast's ID when its action
// runs, by a click or by its ActionKey. Dismiss carries the ID of a toast
// closed by its close mark or by x over it.
func (t *Toasts) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.MouseEvent:
		m := ev.Mouse
		over := -1
		for i := range t.list {
			if !t.list[i].until.IsZero() && inside(t.list[i].rect, m.X, m.Y) {
				over = i
			}
		}
		for i := range t.list {
			t.hold(i, i == over)
		}
		if over < 0 || m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{}
		}
		s := &t.list[over]
		if inside(s.closeAt, m.X, m.Y) || s.Action == "" {
			id := s.ID
			t.Dismiss(t.last, id)
			return ui.Action{Kind: ui.Dismiss, Index: id}
		}
		id := s.ID
		t.Dismiss(t.last, id)
		return ui.Action{Kind: ui.Activate, Index: id, Text: s.Action}
	case ui.KeyEvent:
		for i := len(t.list) - 1; i >= 0; i-- {
			s := &t.list[i]
			if s.gone || s.until.IsZero() {
				continue
			}
			if s.ActionKey != "" && ev.Is(s.ActionKey) {
				id := s.ID
				t.Dismiss(t.last, id)
				return ui.Action{Kind: ui.Activate, Index: id, Text: s.Action}
			}
		}
	}
	return ui.Action{}
}

// Draw draws the stack at the bottom right of r, newest at the bottom.
func (t *Toasts) Draw(f *ui.Frame, r cell.Rect) {
	t.last = f.Now
	t.prune(f.Now)
	w := t.Width
	if w == 0 {
		w = 36
	}
	w = min(w, r.W-2)
	bottom := r.Y + r.H - 3
	for i := len(t.list) - 1; i >= 0; i-- {
		s := &t.list[i]
		if s.until.IsZero() {
			continue
		}
		if at, ok := s.p.Next(f.Now); ok {
			f.Wake(at)
		}
		if !s.held && !s.gone && s.until.After(f.Now) {
			f.Wake(s.until)
		}
		h := 2
		if s.Body == "" {
			h = 1
		}
		mo := f.Motion.Mover(s.p.Value(f.Now))
		box := cell.Rect{X: r.X + r.W - w - 2, Y: bottom - h + 1, W: w, H: h}
		box.X += int((1 - mo.Pos) * float64(w+3))
		s.rect = box
		bottom -= h + 2
		if box.X >= r.X+r.W {
			continue
		}
		t.drawOne(f, s, box, i, mo.Alpha)
	}
}

func (t *Toasts) drawOne(f *ui.Frame, s *toastState, r cell.Rect, i int, alpha float64) {
	clip := r.Intersect(f.Rect())
	if clip.Empty() {
		return
	}
	fd := &s.fd
	faded := false
	if alpha < 1 {
		faded = fd.begin(f, cell.Rect{X: r.X, Y: r.Y - 1, W: r.W + 1, H: r.H + 2}, alpha)
	}
	prev := surface(f, r)
	id := t.ID.Sub(i)
	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
	icon := s.Icon
	if icon == 0 {
		icon = toneIcon(s.Tone)
	}
	tone := s.Tone
	if tone == ui.Neutral {
		tone = ui.Info
	}
	f.Set(r.X+2, r.Y, icon, f.Style(toastIcon.Tone(tone), 0))
	end := r.X + r.W - 2
	cl := cell.Rect{X: end - 1, Y: r.Y, W: 1, H: 1}
	s.closeAt = cell.Rect{X: cl.X - 1, Y: r.Y, W: 3, H: 1}
	f.Set(cl.X, r.Y, f.Glyph.Dismiss, f.Style(toastClose, 0))
	end -= 3
	if s.Action != "" {
		ay := r.Y + r.H - 1
		ae := r.X + r.W - 2
		if s.ActionKey != "" {
			ae -= KbdWidth(s.ActionKey)
			Kbd(f, ae, ay, s.ActionKey)
			ae--
		}
		aw := ui.Width(s.Action)
		f.Text(ae-aw, ay, s.Action, f.Style(toastAction, 0), aw)
	}
	f.TextCut(r.X+4, r.Y, s.Title, f.Style(toastTitle, 0), end-r.X-4)
	if s.Body != "" {
		room := r.W - 6
		if s.Action != "" {
			room -= ui.Width(s.Action) + 2
			if s.ActionKey != "" {
				room -= KbdWidth(s.ActionKey) + 1
			}
		}
		f.TextCut(r.X+4, r.Y+1, s.Body, f.Style(toastBody, 0), room)
	}
	f.Restore(prev)
	if faded {
		fd.end(f, alpha)
	}
}

func toneIcon(t ui.Tone) rune {
	switch t {
	case ui.Success:
		return '\uf058'
	case ui.Warning:
		return '\uf071'
	case ui.Danger:
		return '\uf057'
	}
	return '\uf05a'
}
