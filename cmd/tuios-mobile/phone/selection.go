//go:build mygo0

package phone

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const edgeSpeed = 360

type quoteSelection struct {
	text   *ui.TextBuffer
	span   ui.TextInputRange
	layout *ui.TextLayout
	width  float32
	scroll ui.ScrollState
}

type handleGrab struct {
	held bool
	off  ui.Point
	last time.Time
}

func (a *App) selectReply(c *ui.Context, r Route, view ui.Element) bool {
	if a.comment != nil || view.Selecting() || !view.FocusWithin() {
		return false
	}
	parts := view.SelectedTexts()
	if len(parts) == 0 {
		return false
	}
	var paragraphs []string
	for _, part := range parts {
		paragraphs = append(paragraphs, part.Text)
	}
	buf := ui.NewTextBuffer(strings.Join(paragraphs, "\n"))
	last := parts[len(parts)-1]
	span := ui.TextInputRange{Start: buf.UTF16Offset(parts[0].Start), End: buf.UTF16Offset(buf.Len() - len([]rune(last.Text)) + last.End)}
	if span.Start == span.End {
		return false
	}
	a.comment = &commentEditor{route: r, index: -1, selection: &quoteSelection{text: buf, span: span}}
	c.Invalidate()
	return true
}

func (a *App) selectionBar(c *ui.Context, s *Style, e *commentEditor) {
	q := e.selection
	w, h := c.Size()
	top, _, bottom, _ := c.SafeArea()
	x, sw := a.commentBounds(w, 12)
	width := sw - 40
	if q.width != width {
		q.layout = ui.ShapeText(q.text.String(), ui.Font{Family: UIFont, Size: 16, LineHeight: 1.5}, width)
		q.width = width
		q.scroll.Y = max(0, q.layout.Caret(q.span.Start).Y-48)
	}
	_, height := q.layout.Size()
	room := min(height+44, (h-bottom-top)*.52)
	ui.Column(c.Key("selection")).Absolute().Left(x).Top(top+(h-top-bottom-room-66)/2).
		Width(sw).Radius(appui.CardRadius).Background(s.Raised).Border(1, s.Line2).Clip().Children(func() {
		ui.Row(c).AlignItems(ui.Center).Padding(8).Gap(4).Children(func() {
			quote := func() string { return q.text.Slice(q.text.RuneOffset(q.span.Start), q.text.RuneOffset(q.span.End)) }
			if s.Pill(c.Key("comment"), "Comment", btnPrimary, 48).AutoFocus().Clicked() {
				e.note.Quote = quote()
				e.selection = nil
				c.Invalidate()
			}
			if s.Pill(c.Key("copy"), "Copy", btnGhost, 48).Clicked() {
				if a.Hooks.Copy != nil {
					a.Hooks.Copy(quote())
				} else {
					c.WriteClipboard(quote())
				}
				a.comment = nil
				c.Invalidate()
			}
			ui.Box(c).Grow(1)
			if s.IconButton(c.Key("close"), "x", "Close selection", 44, false).Clicked() {
				a.comment = nil
			}
		})
		s.Hairline(c, 0)
		ui.Scroll(c.Key("excerpt")).Height(room).TrackScroll(&q.scroll).Children(func() {
			canvas := ui.Box(c).Height(height + 44).Shrink(0)
			canvas.Draw(func(p *ui.Painter, box ui.Rect) {
				for _, rect := range q.layout.SelectionRects(q.span) {
					rect.X += box.X + 20
					rect.Y += box.Y + 22
					p.Fill(rect, s.Accent.Alpha(.24), 2)
				}
				p.TextLayout(q.layout, box.X+20, box.Y+22, s.Text)
			})
			canvas.Children(func() {
				for _, start := range []bool{true, false} {
					at := q.span.End
					label := "Selection end"
					if start {
						at = q.span.Start
						label = "Selection start"
					}
					caret := q.layout.Caret(at)
					y := caret.Y + caret.H
					if start {
						y = caret.Y
					}
					handle := ui.Box(c.Key(start)).Absolute().Left(caret.X-2).Top(y).Size(44, 44).Label(label)
					handle.Draw(func(p *ui.Painter, box ui.Rect) {
						x, y := box.X+22, box.Y+22
						line, dot := y-caret.H, y+5
						if start {
							line, dot = y, y-5
						}
						p.Fill(ui.Rect{X: x - 1, Y: line, W: 2, H: caret.H}, s.Accent, 1)
						p.Fill(ui.Rect{X: x - 5, Y: dot - 5, W: 10, H: 10}, s.Accent, 5)
					})
					grab := ui.Local(handle, "grab", func() handleGrab { return handleGrab{} })
					dx, dy, held := handle.Dragged()
					if !held {
						*grab = handleGrab{}
						continue
					}
					x, y, _ := canvas.PointerPosition()
					if !grab.held {
						grab.held = true
						grab.off = ui.Point{X: caret.X - (x - dx), Y: caret.Y + caret.H/2 - (y - dy)}
					}
					old := q.span
					i := q.layout.IndexAt(ui.Point{X: x + grab.off.X, Y: y + grab.off.Y})
					if start {
						q.span.Start = min(i, q.layout.PreviousBoundary(q.span.End))
					} else {
						q.span.End = max(i, q.layout.NextBoundary(q.span.Start))
					}
					now, step, top := c.Now(), float32(0), q.scroll.Y
					if !grab.last.IsZero() {
						step = edgeSpeed * float32(min(now.Sub(grab.last), time.Second/30).Seconds())
					}
					grab.last = now
					if y < top+edgeReach && top > 0 {
						q.scroll.Y = max(0, top-step)
						c.After(time.Second / 60)
					} else if y > top+room-edgeReach && top < height+44-room {
						q.scroll.Y = min(height+44-room, top+step)
						c.After(time.Second / 60)
					}
					if q.span != old {
						c.Invalidate()
					}
				}
			})
		})
	})
}
