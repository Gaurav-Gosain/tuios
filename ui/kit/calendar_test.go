package kit

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func TestCalendarMovesAndPicks(t *testing.T) {
	f := testFrame(40, 12, token.TrueColor)
	c := Calendar{Cursor: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), WeekStart: time.Monday}
	c.Draw(f, cell.Rect{W: CalendarWidth, H: CalendarHeight})
	if got := c.days[0]; !got.Equal(time.Date(2025, 12, 29, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("the grid starts on %v, want Monday 29 December", got)
	}
	c.Update(ui.Event{Kind: ui.KeyEvent, Key: "right"})
	a := c.Update(ui.Event{Kind: ui.KeyEvent, Key: "enter"})
	if a.Kind != ui.Change || a.Text != "2026-02-01" {
		t.Fatalf("right then enter gave %+v", a)
	}
	c.Draw(f, cell.Rect{W: CalendarWidth, H: CalendarHeight})
	r := c.at[10]
	a = c.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: r.X + 1, Y: r.Y, Action: ui.Press, Button: ui.Left}})
	if a.Kind != ui.Change || a.Text != c.days[10].Format("2006-01-02") {
		t.Fatalf("a click on a day gave %+v", a)
	}
}
