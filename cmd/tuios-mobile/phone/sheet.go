package phone

import (
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// sheetSpec is a sheet: a card in the middle of the window on a tablet, and a
// bottom sheet on a phone. pad is the padding of its sides, and 0 leaves the
// sides to the body. A finger can pull the bottom sheet down.
type sheetSpec struct {
	key    string
	width  float32
	pad    float32
	gap    float32
	height float32
	close  func()
}

const (
	askWidth   = 440
	sheetWidth = 560
	cardMargin = 24
	pullClose  = 100
)

// sheetFrame draws the one frame that all questions, forms and file lists share.
// body gets the width of the sheet.
func (a *App) sheetFrame(c *ui.Context, s *Style, o sheetSpec, body func(sw float32)) {
	ui.Overlay(c, func() {
		w, h := c.Size()
		top, _, bottom, _ := c.SafeArea()
		if ui.Box(c.Key(o.key+"-scrim")).Absolute().Left(0).Top(0).Size(w, h).Background(s.Scrim).Label("Close").Clicked() {
			o.close()
		}
		room := h - top - bottom
		middle := ui.Box(c.Key(o.key+"-middle")).Absolute().Left(0).Top(top).Size(w, room)
		if middle.Clicked() {
			o.close()
		}
		el := ui.Column(c.Key(o.key)).Gap(o.gap)
		sw := min(w, o.width)
		if a.wide(c) {
			sw = min(w-2*cardMargin, o.width)
			el.AttachTo(middle, ui.AnchorCenter, ui.AnchorCenter).Width(sw).MaxHeight(room-2*cardMargin).Padding(cardMargin, o.pad)
			if o.height > 0 {
				el.Height(min(o.height, room-2*cardMargin))
			}
			s.sheetLook(el, appui.CardRadius, false)
			el.Children(func() { body(sw) })
			return
		}
		if a.lay.Short {
			sw = min(w, max(o.width, 720))
		}
		el.Absolute().Left((w-sw)/2).Bottom(0).Width(sw).MaxHeight(h-top-12).Padding(10, o.pad, 16+bottom, o.pad)
		if o.height > 0 {
			el.Height(min(o.height+bottom, h-top-12))
		}
		s.sheetLook(el, appui.SheetRadius, true)
		if _, dy, ended := el.DragEnded(); ended && dy > pullClose {
			o.close()
		}
		el.Children(func() {
			s.grabber(c)
			if o.gap == 0 && o.pad == 0 {
				ui.Box(c).Height(8).Shrink(0)
			}
			body(sw)
		})
	})
}

// choices are the two buttons under a question: Cancel, and what the question
// asks for.
func (s *Style) choices(c *ui.Context, key, ok string, risky bool, cancel func()) bool {
	done := false
	ui.Row(c.Key(key+"-choices")).Gap(12).Shrink(0).Margin(4, 0, 0, 0).Children(func() {
		if s.Pill(c.Key(key+"-cancel"), "Cancel", btnSecondary, 48).Grow(1).Basis(0).Clicked() {
			cancel()
		}
		kind := btnPrimary
		if risky {
			kind = btnDanger
		}
		b := s.Pill(c.Key(key+"-ok"), ok, kind, 48).Grow(1).Basis(0)
		if risky {
			b.Background(s.Fill2)
		}
		done = b.Clicked()
	})
	return done
}

// sheetTitle is the header of a sheet that has a button to close it.
func (s *Style) sheetTitle(c *ui.Context, title, sub string, closeIt func()) {
	ui.Row(c.Key("sheet-title")).Padding(0, 12, 8, 24).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			s.Txt(c, title, fontAskT, s.Text).LetterSpacing(-0.3).Wrap().MaxLines(2)
			if sub != "" {
				s.Txt(c, sub, s.Type.Meta, s.Text2).FontFeatures("tnum").SingleLine().Ellipsis("...")
			}
		})
		if s.IconButton(c.Key("close"), "x", "Close", 48, false).Clicked() {
			closeIt()
		}
	})
}

// sheetGap is the space between the grabber of a bottom sheet and its first
// line. A card has no grabber.
func (a *App) sheetGap(c *ui.Context) float32 {
	if a.wide(c) {
		return 0
	}
	return 6
}
