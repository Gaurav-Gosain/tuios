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

func TestCalendarMonthEnds(t *testing.T) {
	for _, tc := range []struct {
		year  int
		month time.Month
		key   string
		want  int
	}{
		{2026, time.January, "pgdown", 28},
		{2024, time.January, "pgdown", 29},
		{2026, time.March, "pgup", 28},
	} {
		start := time.Date(tc.year, tc.month, 31, 0, 0, 0, 0, time.UTC)
		c := Calendar{Cursor: start, Value: start}
		c.Update(ui.Key(tc.key))
		want := time.Date(tc.year, time.February, tc.want, 0, 0, 0, 0, time.UTC)
		if !c.Cursor.Equal(want) || !c.Value.Equal(start) {
			t.Fatalf("%s from %v gave %v with value %v", tc.key, start, c.Cursor, c.Value)
		}
		c.Cursor = start
		c.Draw(testFrame(40, 12, token.TrueColor), cell.Rect{W: CalendarWidth, H: CalendarHeight})
		arrow := c.next
		if tc.key == "pgup" {
			arrow = c.prev
		}
		c.Update(ui.Click(arrow.X, arrow.Y))
		if !c.Cursor.Equal(want) {
			t.Fatalf("click from %v gave %v", start, c.Cursor)
		}
	}
}
