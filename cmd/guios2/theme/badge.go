package theme

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// CountBadgeBox and CountBadgeText style the soft-rectangle count badges
// (Inbox, Review, Changes) with cap-height ink centering.
var (
	CountBadgeBox = s.Of(
		s.MinWidth(21), s.Height(20), s.Padding(0, 6), s.Radius(6),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
	)
	CountBadgeText = s.Of(
		s.FontSize(12), s.FontWeight(s.Semibold), s.FontFeatures("tnum"), s.SingleLine(true),
		s.TextBoxTrim(s.TrimBoth), s.TextBoxEdge(s.EdgeCap, s.EdgeAlphabetic),
	)
)

// CountBadge draws a soft-rectangle count badge whose digit ink is centered
// vertically inside the box and animates cleanly on appearance and updates
// without rebuilding DOM nodes.
func CountBadge[V ui.StringValue](text V, bg, fg func() s.Color) ui.Element {
	return ui.Box().Style(CountBadgeBox, s.Background(bg), s.Overflow(s.Clip), MotionPillStyle()).Children(func() {
		ui.Text(text).Style(CountBadgeText, s.TextColor(fg), MotionColorStyle())
	})
}
