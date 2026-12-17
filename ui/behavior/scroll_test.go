package behavior

import (
	"testing"
	"time"

	"tuios.dev/ui/motion"
)

func TestScrollClamp(t *testing.T) {
	var s Scroll
	s.SetSize(100, 10)
	s.By(-5)
	if s.Offset != 0 {
		t.Fatalf("offset %d, want 0", s.Offset)
	}
	s.By(500)
	if s.Offset != 90 || !s.AtEnd() {
		t.Fatalf("offset %d, want 90 at the end", s.Offset)
	}
	s.Page(-1)
	if s.Offset != 81 {
		t.Fatalf("page up: offset %d, want 81", s.Offset)
	}
	s.SetSize(5, 10)
	if s.Offset != 0 || s.Overflows() {
		t.Fatalf("short content: offset %d overflows %v", s.Offset, s.Overflows())
	}
}

func TestScrollFollow(t *testing.T) {
	s := Scroll{Follow: true}
	s.SetSize(20, 10)
	if s.Offset != 10 {
		t.Fatalf("offset %d, want 10", s.Offset)
	}
	s.SetSize(25, 10)
	if s.Offset != 15 {
		t.Fatalf("growth while following: offset %d, want 15", s.Offset)
	}
	s.By(-3)
	s.SetSize(30, 10)
	if s.Offset != 12 || s.Following() {
		t.Fatalf("paused follow: offset %d following %v", s.Offset, s.Following())
	}
	s.End()
	s.SetSize(31, 10)
	if s.Offset != 21 {
		t.Fatalf("resumed follow: offset %d, want 21", s.Offset)
	}
}

func TestScrollReveal(t *testing.T) {
	var s Scroll
	s.SetSize(100, 10)
	s.Reveal(50, 2)
	if s.Offset != 43 {
		t.Fatalf("reveal below: offset %d, want 43", s.Offset)
	}
	s.Reveal(44, 2)
	if s.Offset != 42 {
		t.Fatalf("reveal above: offset %d, want 42", s.Offset)
	}
	s.Reveal(47, 2)
	if s.Offset != 42 {
		t.Fatalf("visible line moved the view to %d", s.Offset)
	}
}

func TestScrollThumb(t *testing.T) {
	var s Scroll
	s.SetSize(100, 10)
	st, sz := s.Thumb(10, 0)
	if st != 0 || sz != 2 {
		t.Fatalf("top thumb %d+%d", st, sz)
	}
	st, _ = s.Thumb(10, 90)
	if st != 18 {
		t.Fatalf("end thumb starts at %d, want 18", st)
	}
	if got := s.FromTrack(10, 18); got != 90 {
		t.Fatalf("drag to the end: %d", got)
	}
	if got := s.FromTrack(10, 9); got != 45 {
		t.Fatalf("drag to the middle: %d", got)
	}
	s.SetSize(5, 10)
	if _, sz := s.Thumb(10, 0); sz != 0 {
		t.Fatalf("no overflow, thumb size %d", sz)
	}
}

func TestScrollSpring(t *testing.T) {
	var s Scroll
	s.SetSize(100, 10)
	now := time.Unix(1000, 0)
	if got := s.Shown(now, motion.Full); got != 0 {
		t.Fatalf("first frame %v", got)
	}
	s.To(40)
	now = now.Add(16 * time.Millisecond)
	s.Shown(now, motion.Full)
	if _, ok := s.Next(now); !ok {
		t.Fatal("a moving scroll asks for no frame")
	}
	for range 200 {
		now = now.Add(16 * time.Millisecond)
		s.Shown(now, motion.Full)
	}
	if got := s.ShownLine(now, motion.Full); got != 40 {
		t.Fatalf("settled at %d, want 40", got)
	}
	if _, ok := s.Next(now); ok {
		t.Fatal("a settled scroll still asks for frames")
	}
	s.To(0)
	if got := s.Shown(now, motion.Basic); got != 0 {
		t.Fatalf("basic motion did not jump: %v", got)
	}
}

func BenchmarkScrollShown(b *testing.B) {
	var s Scroll
	s.SetSize(1000, 40)
	now := time.Unix(1000, 0)
	b.ReportAllocs()
	for i := range b.N {
		s.To(i % 900)
		now = now.Add(time.Millisecond)
		s.Shown(now, motion.Full)
		s.Thumb(40, float64(s.Offset))
	}
}
