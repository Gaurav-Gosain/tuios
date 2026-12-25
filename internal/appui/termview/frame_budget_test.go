package termview

import (
	"fmt"
	"image/color"
	"reflect"
	"strings"
	"testing"
)

func TestFrameRunCacheParityAndAllocs(t *testing.T) {
	var sb strings.Builder
	for i := range 140 {
		fmt.Fprintf(&sb, "\x1b[38;5;%dmrow-%03d\x1b[0m \x1b[1;32mPASS\x1b[0m pkg/phone/termdraw.go:%d\r\n", 30+(i%180), i, i*11)
	}
	screen := sb.String()
	pal := Palette{Fg: color.RGBA{230, 230, 230, 255}, Bg: color.RGBA{18, 18, 22, 255}}

	a := New(80, 36, pal, nil)
	_, _ = a.Write([]byte(screen))
	b := New(80, 36, pal, nil)
	_, _ = b.Write([]byte(screen))

	for _, off := range []int{0, 10, 40, 20, 0} {
		a.ScrollBy(off - a.Offset())
		b.ScrollBy(off - b.Offset())
		fa := a.Frame()
		b.invalidateLocked()
		fb := b.Frame()
		if !reflect.DeepEqual(fa, fb) {
			t.Fatalf("offset %d: cached Frame differs from fresh Frame", off)
		}
	}

	_, _ = a.Write([]byte("\x1b[31mupdated line\x1b[0m\r\n"))
	_, _ = b.Write([]byte("\x1b[31mupdated line\x1b[0m\r\n"))
	if !reflect.DeepEqual(a.Frame(), b.Frame()) {
		t.Fatal("cached Frame did not invalidate after Write")
	}

	pal2 := Palette{Fg: color.RGBA{200, 210, 220, 255}, Bg: color.RGBA{10, 10, 12, 255}}
	a.SetPalette(pal2)
	b.SetPalette(pal2)
	if !reflect.DeepEqual(a.Frame(), b.Frame()) {
		t.Fatal("cached Frame did not invalidate after SetPalette")
	}

	a.Resize(60, 24)
	b.Resize(60, 24)
	if !reflect.DeepEqual(a.Frame(), b.Frame()) {
		t.Fatal("cached Frame did not invalidate after Resize")
	}

	_ = a.Frame()
	allocs := testing.AllocsPerRun(50, func() {
		_ = a.Frame()
	})
	if allocs > 5 {
		t.Fatalf("cached Frame allocated %.1f objects/call, want <= 5", allocs)
	}
}
