package kit

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func TestSkeletonShimmers(t *testing.T) {
	f := testFrame(60, 1, token.TrueColor)
	f.Motion = motion.Full
	f.Begin(time.UnixMilli(500))
	Skeleton(f, cell.Rect{W: 60, H: 1})
	seen := map[cell.Color]bool{}
	for x := 1; x < 59; x++ {
		seen[f.Buf.Tab.StyleOf(f.Buf.At(x, 0).Style).Bg] = true
	}
	if len(seen) < 3 {
		t.Fatalf("the band shows %d colours, want a gradient", len(seen))
	}
	if _, _, ok := f.Clock.End(); !ok {
		t.Fatal("a shimmering skeleton asked for no frame")
	}

	f = testFrame(200, 1, token.TrueColor)
	f.Motion = motion.Full
	f.Begin(time.UnixMilli(0))
	Skeleton(f, cell.Rect{X: 150, W: 20, H: 1})
	at, _, ok := f.Clock.End()
	if !ok || at.Sub(f.Now) < 500*time.Millisecond {
		t.Fatalf("a skeleton far from the band woke after %v, want a sleep until the band comes", at.Sub(f.Now))
	}

	f = testFrame(60, 1, token.TrueColor)
	Skeleton(f, cell.Rect{W: 60, H: 1})
	if _, _, ok := f.Clock.End(); ok {
		t.Fatal("a still skeleton asked for a frame")
	}
}

func TestSkeletonFrameRate(t *testing.T) {
	f := testFrame(120, 3, token.TrueColor)
	f.Motion = motion.Full
	start := time.UnixMilli(0)
	now, frames := start, 0
	for now.Sub(start) < 10*time.Second {
		f.Begin(now)
		Skeleton(f, cell.Rect{X: 44, W: 34, H: 1})
		Skeleton(f, cell.Rect{X: 44, Y: 2, W: 34, H: 1})
		at, _, ok := f.Clock.End()
		if !ok || !at.After(now) {
			t.Fatalf("frame %d at %v asked for no later frame", frames, now.Sub(start))
		}
		now = at
		frames++
	}
	t.Logf("%d frames in 10 s", frames)
	if frames > 50 {
		t.Fatalf("a skeleton drew %d frames in 10 s, want at most 50", frames)
	}
}
