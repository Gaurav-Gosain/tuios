package start

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

type tourStep struct {
	ids         []string
	title, body func() string
}

var tourSteps = []tourStep{
	{[]string{"palette.open"}, locales.TourPaletteTitle, locales.TourPaletteBody},
	{[]string{"pane.split.right", "pane.split.down"}, locales.TourSplitTitle, locales.TourSplitBody},
	{[]string{"pane.next", "pane.previous", "pane.left", "pane.right", "pane.up", "pane.down"}, locales.TourMoveTitle, locales.TourMoveBody},
	{[]string{"pane.zoom"}, locales.TourZoomTitle, locales.TourZoomBody},
	{[]string{"find.open"}, locales.TourFindTitle, locales.TourFindBody},
	{[]string{"agents.toggle"}, locales.TourAgentsTitle, locales.TourAgentsBody},
}

// StartTour opens the tour at its first step.
func (st *Start) StartTour() { st.Step.Set(0) }

func (st *Start) saw(id string) {
	n := st.Step.Peek()
	if n < 0 || n >= len(tourSteps) || !slices.Contains(tourSteps[n].ids, id) {
		return
	}
	st.Step.Set(n + 1)
}

var (
	tourCard = s.Of(s.Position(s.Absolute), s.Right(16), s.Bottom(16), s.Width(340), s.ZIndex(900), s.Radius(12),
		s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2), s.Padding(14, 16), s.Gap(10),
		s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Spread: -10, Color: s.RGBA(0, 0, 0, 0.6)}), s.TextColor(theme.Text))
	tourHead  = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	tourLabel = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.AccentText), s.SingleLine(true))
	tourCount = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.Grow(1), s.TextAlign(s.End))
	tourTitle = s.Of(s.FontSize(14), s.FontWeight(s.Semibold))
	tourBody  = s.Of(s.FontSize(13), s.TextColor(theme.Text2), s.LineHeight(1.45))
	tourFoot  = s.Of(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center))
	dot       = s.Of(s.Width(6), s.Height(6), s.Radius(3))
	closeBtn  = s.Of(s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.TextColor(theme.Text3), s.Hover(s.Background(s.Palette.SurfaceHover)))
)

// TourView shows the tour card at the bottom right while the tour is open.
func (st *Start) TourView() {
	ui.DynamicOn(st.Step.Get, func(n int) {
		if n < 0 {
			return
		}
		done := n >= len(tourSteps)
		head, body := locales.TourDoneTitle(), locales.TourDoneBody()
		keys := ""
		if !done {
			head, body = tourSteps[n].title(), tourSteps[n].body()
			for _, id := range tourSteps[n].ids {
				if keys = st.keys(id); keys != "" {
					break
				}
			}
		}
		ui.Column().Style(tourCard).Label(locales.TourLabel(head)).Children(func() {
			ui.Row().Style(tourHead).Children(func() {
				ui.Text(locales.TourHeader()).Style(tourLabel)
				count := ""
				if !done {
					count = locales.TourStep(n+1, len(tourSteps))
				}
				ui.Text(count).Style(tourCount)
				ui.ButtonBase().Style(closeBtn).Label(locales.TourClose()).OnClick(func() { st.Step.Set(-1) }).
					Children(func() { ui.Icon(iconClose).Style(s.Width(14), s.Height(14)) })
			})
			ui.Text(head).Style(tourTitle)
			ui.Text(body).Style(tourBody)
			if !done {
				if keys != "" {
					ui.Row().Children(func() { ui.Text(keys).Style(keyCap) })
				} else {
					ui.Text(locales.TourNoKey()).Style(tourBody, s.TextColor(theme.Text3))
				}
			}
			ui.Row().Style(tourFoot).Children(func() {
				for i := range tourSteps {
					col := theme.Line2
					if i < n {
						col = theme.Accent
					}
					ui.Box().Style(dot, s.Background(col))
				}
				ui.Box().Style(s.Grow(1))
				if done {
					dialog.PrimaryButton(locales.ActionLearnTutor(), st.keys("learn.tutor"), func() {
						st.Step.Set(-1)
						st.run("learn.tutor")
					})
				} else {
					dialog.SecondaryButton(locales.TourSkip(), "", func() { st.Step.Set(n + 1) })
				}
			})
		})
	})
}
