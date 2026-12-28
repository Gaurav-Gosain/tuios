package phone

import (
	"fmt"
	"strings"
	"testing"
	"unsafe"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func TestShapeKeysReleaseTerminalRows(t *testing.T) {
	var f faces
	spaces := strings.Repeat(" ", 4093)
	tt := ui.NewTesterWith(func() {
		ui.Box().Style(s.Grow(1)).Draw(func(pt *ui.Painter, _ ui.Rect) {
			f.set(pt, 12)
			for i := range 512 {
				row := fmt.Sprintf("%03d", i) + spaces
				text := row[:3]
				run := termview.Run{Text: text, Cells: 3}
				l := f.shape(pt, run, rune(text[0]))
				if unsafe.StringData(l.Params.Text) == unsafe.StringData(text) {
					t.Fatal("The layout keeps the source row.")
				}
				if l.Params.Text != text || l != f.shape(pt, run, rune(text[0])) {
					t.Fatal("The layout changed for the same text.")
				}
			}
		})
	}, 180, 40, ui.TesterOptions{})
	defer tt.Close()
	if len(f.shaped) != 512 {
		t.Fatalf("Got %d layouts. The cache must hold 512.", len(f.shaped))
	}
	retained := 0
	for k, l := range f.shaped {
		if unsafe.StringData(k.text) != unsafe.StringData(l.Params.Text) {
			retained++
		}
	}
	if retained > 0 {
		t.Fatalf("%d keys keep the source row.", retained)
	}
}
