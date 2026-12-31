package snapshot_test

import (
	"fmt"
	"testing"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

// TestApplyOverOldHistoryKeepsTheState applies a snapshot to a terminal whose
// own history ends before the history of the snapshot, so the old lines go.
// The modes, the pen and the scroll region of the snapshot must stay.
func TestApplyOverOldHistoryKeepsTheState(t *testing.T) {
	src, dst := vt.NewWithScrollback(20, 5, 50), vt.NewWithScrollback(20, 5, 50)
	defer src.Close()
	defer dst.Close()
	for i := range 12 {
		line := fmt.Appendf(nil, "line %d\r\n", i)
		_, _ = src.Write(line)
		_, _ = dst.Write(line)
	}
	for i := range 200 {
		_, _ = src.Write(fmt.Appendf(nil, "later %d\r\n", i))
	}
	_, _ = src.Write([]byte("\x1b[2;4r\x1b[?6h\x1b[31mred"))
	want := snapshot.Capture(src, 20, 5, 50, 0)
	if err := snapshot.Apply(dst, want); err != nil {
		t.Fatal(err)
	}
	got := snapshot.Capture(dst, 20, 5, 50, 0)
	if fmt.Sprint(got.Margins) != fmt.Sprint(want.Margins) || fmt.Sprint(got.Modes) != fmt.Sprint(want.Modes) || got.CursorX != want.CursorX || got.CursorY != want.CursorY {
		t.Fatalf("margins %v modes %v cursor %d,%d, want %v %v %d,%d", got.Margins, got.Modes, got.CursorX, got.CursorY, want.Margins, want.Modes, want.CursorX, want.CursorY)
	}
	if (got.Pen == nil) != (want.Pen == nil) || got.Pen != nil && fmt.Sprintf("%+v", *got.Pen) != fmt.Sprintf("%+v", *want.Pen) {
		t.Fatalf("pen %+v, want %+v", got.Pen, want.Pen)
	}
}
