package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
)

var (
	calTitle    = ui.DefineSlot("calendar.title", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	calNav      = ui.DefineSlot("calendar.nav", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	calNavHover = ui.DefineSlot("calendar.nav.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	calWeekday  = ui.DefineSlot("calendar.weekday", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	calDay      = ui.DefineSlot("calendar.day", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	calOther    = ui.DefineSlot("calendar.other", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	calToday    = ui.DefineSlot("calendar.today", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent, Attrs: cell.Bold})
	calCursor   = ui.DefineSlot("calendar.cursor", ui.Spec{Bg: ui.Step, Fg: ui.Ink})
	calCursorC  = ui.DefineSlot("calendar.cursor.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Step})
	calChosen   = ui.DefineSlot("calendar.chosen", ui.Spec{Bg: ui.Solid, Fg: ui.OnSolid, Tone: ui.Accent, Attrs: cell.Bold})
	calChosenC  = ui.DefineSlot("calendar.chosen.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Solid, Tone: ui.Accent})
	calFlatPick = ui.DefineSlot("calendar.flat.chosen", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Reverse | cell.Bold})
	calFlatCur  = ui.DefineSlot("calendar.flat.cursor", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Line: cell.SingleUnderline})
)

// CalendarWidth and CalendarHeight are the cells a Calendar draws in.
const (
	CalendarWidth  = 28
	CalendarHeight = 9
)

// Calendar is a month grid for picking a date. The arrow keys move the
// cursor by a day or a week, page up and page down move by a month, and
// enter or space picks the day under the cursor. A click picks a day, and
// the arrows in the title and the wheel change the month.
type Calendar struct {
	ID hit.ID
	// Value is the picked day. The zero time is no day.
	Value time.Time
	// Cursor is the day the keyboard is on. Zero starts on Value, or on
	// today.
	Cursor time.Time
	// WeekStart is the first day of each week row.
	WeekStart time.Weekday
	Focused   bool
	Name      string

	days      [42]time.Time
	at        [42]cell.Rect
	prev      cell.Rect
	next      cell.Rect
	today     time.Time
	titleYear int
	titleMon  time.Month
	titleText string
}

var calDayText = [32]string{
	"", " 1", " 2", " 3", " 4", " 5", " 6", " 7", " 8", " 9",
	"10", "11", "12", "13", "14", "15", "16", "17", "18", "19",
	"20", "21", "22", "23", "24", "25", "26", "27", "28", "29",
	"30", "31",
}

func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (c *Calendar) cursor() time.Time {
	if c.Cursor.IsZero() {
		switch {
		case !c.Value.IsZero():
			c.Cursor = day(c.Value)
		case !c.today.IsZero():
			c.Cursor = c.today
		default:
			c.Cursor = day(time.Now())
		}
	}
	return c.Cursor
}

// Update moves the cursor and picks days. It reports Change, with the day
// as 2006-01-02 in Text, when a day is picked.
func (c *Calendar) Update(ev ui.Event) ui.Action {
	cur := c.cursor()
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		switch {
		case m.Action == ui.Wheel && m.Button == ui.WheelUp:
			c.Cursor = calendarMonth(cur, -1)
			return ui.Action{Kind: ui.Handled}
		case m.Action == ui.Wheel && m.Button == ui.WheelDown:
			c.Cursor = calendarMonth(cur, 1)
			return ui.Action{Kind: ui.Handled}
		case m.Action != ui.Press || m.Button != ui.Left:
			return ui.Action{}
		case inside(c.prev, m.X, m.Y):
			c.Cursor = calendarMonth(cur, -1)
			return ui.Action{Kind: ui.Handled}
		case inside(c.next, m.X, m.Y):
			c.Cursor = calendarMonth(cur, 1)
			return ui.Action{Kind: ui.Handled}
		}
		for i, r := range c.at {
			if inside(r, m.X, m.Y) {
				c.Cursor = c.days[i]
				return c.pick()
			}
		}
		return ui.Action{}
	}
	switch {
	case ev.Is("left", "h"):
		c.Cursor = cur.AddDate(0, 0, -1)
	case ev.Is("right", "l"):
		c.Cursor = cur.AddDate(0, 0, 1)
	case ev.Is("up", "k"):
		c.Cursor = cur.AddDate(0, 0, -7)
	case ev.Is("down", "j"):
		c.Cursor = cur.AddDate(0, 0, 7)
	case ev.Is("pgup"):
		c.Cursor = calendarMonth(cur, -1)
	case ev.Is("pgdown"):
		c.Cursor = calendarMonth(cur, 1)
	case ev.Is("home"):
		c.Cursor = cur.AddDate(0, 0, -int((cur.Weekday()-c.WeekStart+7)%7))
	case ev.Is("end"):
		c.Cursor = cur.AddDate(0, 0, 6-int((cur.Weekday()-c.WeekStart+7)%7))
	case ev.Is("enter", "space"):
		return c.pick()
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func calendarMonth(t time.Time, delta int) time.Time {
	first := t.AddDate(0, delta, 1-t.Day())
	last := first.AddDate(0, 1, -1)
	return first.AddDate(0, 0, min(t.Day(), last.Day())-1)
}

func (c *Calendar) pick() ui.Action {
	c.Value = c.Cursor
	return ui.Action{Kind: ui.Change, Text: c.Value.Format("2006-01-02")}
}

// Draw draws the month of the cursor in the top left of r: a title with
// arrows, the weekday names, and six week rows.
func (c *Calendar) Draw(f *ui.Frame, r cell.Rect) {
	c.today = day(f.Now)
	cur := c.cursor()
	if r.W < CalendarWidth || r.H < CalendarHeight {
		return
	}
	x0 := r.X
	first := time.Date(cur.Year(), cur.Month(), 1, 0, 0, 0, 0, time.UTC)
	if c.titleText == "" || c.titleYear != first.Year() || c.titleMon != first.Month() {
		c.titleYear, c.titleMon = first.Year(), first.Month()
		c.titleText = first.Format("January 2006")
	}
	title := c.titleText
	f.Text(x0+(CalendarWidth-ui.Width(title))/2, r.Y, title, f.Style(calTitle, 0), CalendarWidth-4)
	pg, ng := '\uf053', '\uf054'
	if f.Glyph == &ui.ASCIIGlyphs {
		pg, ng = '<', '>'
	}
	c.prev = cell.Rect{X: x0, Y: r.Y, W: 3, H: 1}
	c.next = cell.Rect{X: x0 + CalendarWidth - 3, Y: r.Y, W: 3, H: 1}
	for k, nr := range [2]cell.Rect{c.prev, c.next} {
		g := pg
		if k == 1 {
			g = ng
		}
		st := calNav
		if c.ID != 0 {
			id := c.ID.Sub(42 + k)
			f.Region(hit.Region{Rect: nr, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer})
			if f.Hovered(id) {
				st = calNavHover
			}
		}
		f.Set(nr.X+1, nr.Y, g, f.Style(st, 0))
	}
	ws := f.Style(calWeekday, 0)
	for i := range 7 {
		name := time.Weekday((int(c.WeekStart) + i) % 7).String()[:2]
		f.Text(x0+i*4+1, r.Y+2, name, ws, 2)
	}
	lead := int((first.Weekday() - c.WeekStart + 7) % 7)
	start := first.AddDate(0, 0, -lead)
	flat := f.Flat() || f.Glyph.CapL == ' '
	for i := range 42 {
		d := start.AddDate(0, 0, i)
		c.days[i] = d
		cr := cell.Rect{X: x0 + (i%7)*4, Y: r.Y + 3 + i/7, W: 4, H: 1}
		c.at[i] = cr
		id := c.ID.Sub(i)
		if c.ID != 0 {
			f.Region(hit.Region{Rect: cr, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		}
		num := calDayText[d.Day()]
		body, cp := calDay, ui.Slot(0)
		switch {
		case !c.Value.IsZero() && d.Equal(day(c.Value)):
			body, cp = calChosen, calChosenC
			if flat {
				body, cp = calFlatPick, 0
			}
		case c.Focused && d.Equal(cur), c.ID != 0 && f.Hovered(id):
			body, cp = calCursor, calCursorC
			if flat {
				body, cp = calFlatCur, 0
			}
		case d.Equal(c.today):
			body = calToday
		case d.Month() != first.Month():
			body = calOther
		}
		if cp != 0 {
			f.Set(cr.X, cr.Y, f.Glyph.CapL, f.Style(cp, 0))
			f.Set(cr.X+3, cr.Y, f.Glyph.CapR, f.Style(cp, 0))
		}
		f.Text(cr.X+1, cr.Y, num, f.Style(body, 0), 2)
	}
	if f.Reporting() {
		nd := ui.Node{ID: c.ID, Name: c.Name, Kind: "calendar", Label: c.Name, Rect: r, Acts: ui.CanSelect,
			Value: cur.Format("2006-01-02"), Prev: "left", Next: "right"}
		if !c.Value.IsZero() {
			nd.Value = c.Value.Format("2006-01-02")
		}
		if c.Focused {
			nd.Flags |= ui.NodeFocused
		}
		f.Report(&nd)
	}
}
