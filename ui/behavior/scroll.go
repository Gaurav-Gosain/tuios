package behavior

import (
	"math"
	"time"

	"tuios.dev/ui/motion"
)

// Scroll is the state of a view that shows View lines of Content lines. It
// holds no drawing and no timers. Offset is where the view is going. Shown
// is where it is drawn, which springs toward Offset under full motion.
type Scroll struct {
	// Offset is the first visible line. Methods keep it in [0, Max()].
	Offset int
	// Content is the number of lines, View the number the view shows.
	Content, View int
	// Follow keeps the view on the last line: content that grows pulls the
	// view down with it. Scrolling up pauses it, and scrolling back to the
	// end resumes it.
	Follow bool

	pos  motion.Spring
	live bool
	away bool
}

// SetSize sets the content and view sizes. A view in follow mode that was
// not scrolled away from the end moves to the end.
func (s *Scroll) SetSize(content, view int) {
	s.Content, s.View = max(content, 0), max(view, 0)
	if s.Follow && !s.away {
		s.Offset = s.Max()
	}
	s.clamp()
}

// Max is the largest offset.
func (s *Scroll) Max() int { return max(s.Content-s.View, 0) }

// Overflows reports whether the content is longer than the view.
func (s *Scroll) Overflows() bool { return s.Content > s.View }

// AtEnd reports whether the last line is in view.
func (s *Scroll) AtEnd() bool { return s.Offset >= s.Max() }

// Following reports whether new content will pull the view down.
func (s *Scroll) Following() bool { return s.Follow && !s.away }

// To moves the view so line n is the first visible line. Moving away from
// the end pauses follow mode, and moving to the end resumes it.
func (s *Scroll) To(n int) {
	s.Offset = n
	s.clamp()
	s.away = s.Offset < s.Max()
}

// By moves the view n lines, down for a positive n.
func (s *Scroll) By(n int) { s.To(s.Offset + n) }

// Page moves the view one page less one line, so a line of context stays.
// dir is +1 for down and -1 for up.
func (s *Scroll) Page(dir int) { s.By(dir * max(s.View-1, 1)) }

// Top moves to the first line.
func (s *Scroll) Top() { s.To(0) }

// End moves to the last line.
func (s *Scroll) End() { s.To(s.Max()) }

// Reveal moves the view the least it can so line n is visible, keeping pad
// lines of context around it when there is room.
func (s *Scroll) Reveal(n, pad int) {
	pad = min(max(pad, 0), max((s.View-1)/2, 0))
	if n-pad < s.Offset {
		s.To(n - pad)
	} else if n+pad >= s.Offset+s.View {
		s.To(n + pad - s.View + 1)
	}
}

func (s *Scroll) clamp() { s.Offset = min(max(s.Offset, 0), s.Max()) }

// Shown is the offset to draw at now. Under full motion it springs toward
// Offset. At basic and off it jumps, as a fade of a scroll reads as noise.
// Call Next after it to learn when the next frame is due.
func (s *Scroll) Shown(now time.Time, l motion.Level) float64 {
	t := float64(s.Offset)
	if l != motion.Full || !s.live {
		s.pos = motion.NewSpring(motion.Snappy, t)
		s.pos.Update(now)
		s.live = true
		return t
	}
	s.pos.Target = t
	s.pos.Update(now)
	return s.pos.Pos
}

// ShownLine is Shown rounded to a whole line.
func (s *Scroll) ShownLine(now time.Time, l motion.Level) int {
	return int(math.Round(s.Shown(now, l)))
}

// Next reports when the shown offset next moves, if it does. Lines round to
// whole cells and the thumb to half cells of a track about View cells tall,
// so the offset settles once neither can move.
func (s *Scroll) Next(now time.Time) (time.Time, bool) {
	scale := 1.0
	if over := s.Content - s.View; over > 0 {
		scale = max(scale, 2*float64(s.View)/float64(over))
	}
	return s.pos.NextCell(now, scale)
}

// Thumb places the thumb on a track of track cells, in half cells: the thumb
// starts at half cell start and is size half cells long. It is zero when the
// content fits.
func (s *Scroll) Thumb(track int, offset float64) (start, size int) {
	if !s.Overflows() || track <= 0 {
		return 0, 0
	}
	h := track * 2
	size = min(max(h*s.View/s.Content, 2), h)
	free := h - size
	m := s.Max()
	start = int(math.Round(float64(free) * min(max(offset, 0), float64(m)) / float64(m)))
	return start, size
}

// FromTrack is the offset that puts the thumb's top at half cell y of a track
// of track cells: what a thumb drag asks for.
func (s *Scroll) FromTrack(track, y int) int {
	_, size := s.Thumb(track, 0)
	free := track*2 - size
	if free <= 0 {
		return 0
	}
	return int(math.Round(float64(min(max(y, 0), free)) * float64(s.Max()) / float64(free)))
}
