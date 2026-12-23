package phone

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type replyComment struct{ Quote, Text string }

func commentMessage(comments []replyComment, text string) string {
	if len(comments) == 0 {
		return text
	}
	var b strings.Builder
	for _, n := range comments {
		quote := strings.ReplaceAll(strings.ReplaceAll(n.Quote, "\r\n", "\n"), "\r", "\n")
		b.WriteString("> ")
		b.WriteString(strings.ReplaceAll(quote, "\n", "\n> "))
		b.WriteString("\n\n")
		b.WriteString(n.Text)
		b.WriteString("\n\n")
	}
	b.WriteString(text)
	return strings.TrimSpace(b.String())
}

type commentEditor struct {
	route     Route
	index     int
	note      replyComment
	selection *quoteSelection
	warning   string
}

func (a *App) saveComments(r Route, notes []replyComment) bool {
	m := a.mediaFor(r)
	if m.busy != "" {
		return false
	}
	u, err := a.storeAttachments(r, m.id, m.images, notes)
	if err != nil {
		m.notice = "The device cannot save the comments. Free some space and try again."
		return false
	}
	m.id, m.comments, m.notice = u.ID, u.Comments, ""
	return true
}

func (a *App) commentChips(c *ui.Context, s *Style, r Route, m *promptMedia) {
	if len(m.comments) == 0 {
		return
	}
	_, h := c.Size()
	ui.Scroll(c.Key("comments-"+r.key())).MaxHeight(min(204, h*.28)).Shrink(0).Margin(8, 12, 0, 12).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			for i, n := range m.comments {
				ui.Row(c.Key(i)).AlignItems(ui.Center).Radius(appui.PhoneSelRadius).Background(s.Well).PaddingRight(4).Children(func() {
					edit := ui.ButtonBase(c.Key("edit")).Grow(1).Basis(0).Row().Gap(12).AlignItems(ui.Center).Padding(10, 4, 10, 16).Label("Edit comment " + itoa(i+1)).Children(func() {
						Icon(c, "message-square", 18, s.Accent).Shrink(0)
						ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
							s.Txt(c, n.Text, appui.Font{Size: 15, Line: 20, Weight: 600}, s.Text).SingleLine().Ellipsis("…").TextAlign(ui.Start)
							s.Txt(c, n.Quote, s.Type.Meta, s.Text2).SingleLine().Ellipsis("…").TextAlign(ui.Start)
						})
					})
					if edit.Clicked() {
						a.comment = &commentEditor{route: r, index: i, note: n}
					}
					if s.IconButton(c.Key("remove"), "x", "Remove comment "+itoa(i+1), 48, false).Clicked() && m.busy == "" {
						a.saveComments(r, slices.Delete(slices.Clone(m.comments), i, i+1))
						c.Invalidate()
					}
				})
			}
		})
	})
}

// Center the controls over the conversation when its column is wide enough.
func (a *App) commentBounds(w, margin float32) (float32, float32) {
	left := float32(0)
	if a.lay.Regions > 1 {
		left = a.lay.List + appui.RailWidth
		if a.lay.Second.X > 0 {
			left = a.lay.Second.X
		}
		if w-left < 320 {
			left = 0
		}
	}
	width := min(w-left-2*margin, 560)
	return left + (w-left-width)/2, width
}

func (a *App) commentSheet(c *ui.Context, s *Style, e *commentEditor) {
	ui.Overlay(c, func() {
		w, h := c.Size()
		top, _, bottom, _ := c.SafeArea()
		if ui.Box(c.Key("shade")).Absolute().Left(0).Top(0).Size(w, h).Background(s.Scrim).Clicked() {
			a.comment = nil
		}
		if e.selection != nil {
			a.selectionBar(c, s, e)
			return
		}
		x, sw := a.commentBounds(w, 0)
		m := a.mediaFor(e.route)
		ui.Column(c.Key("comment-sheet")).Absolute().Left(x).Bottom(bottom).Width(sw).MaxHeight(h-top-bottom).
			Padding(8, 16, 16, 16).Gap(10).Background(s.Sheet).Radius(appui.CardRadius, appui.CardRadius, 0, 0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).PaddingLeft(4).Gap(10).Children(func() {
				Icon(c, "message-square", 18, s.Accent)
				title := "Comment"
				if e.index >= 0 {
					title = "Edit comment"
				}
				s.Txt(c, title, fontHeader, s.Text).Grow(1)
				if s.IconButton(c.Key("cancel"), "x", "Cancel", 44, false).Clicked() {
					a.comment = nil
				}
			})
			ui.Row(c).AlignItems(ui.Stretch).Padding(0, 4, 2, 4).Gap(12).Children(func() {
				ui.Box(c).Width(3).Radius(2).Background(s.Accent)
				s.Txt(c, e.note.Quote, s.Type.RowLine, s.Text2).Wrap().MaxLines(3).Ellipsis("…").Grow(1).Basis(0)
			})
			if e.warning != "" {
				s.Txt(c, e.warning, s.Type.Meta, s.Err).Wrap()
			}
			ui.Row(c).Padding(4, 4, 4, 16).Gap(8).Radius(24).Background(s.Well).AlignItems(ui.End).Shrink(0).Children(func() {
				ui.TextAreaBase(c.Key("field"), &e.note.Text).Label("Comment text").Placeholder("Add a comment").PlaceholderColor(s.Text3).Padding(11, 0).Font(UIFont).FontSize(16).FixedLineHeight(22).Lines(1, 3).Autocorrect(true).TextColor(s.Text).Grow(1).Basis(0).AutoFocus()
				text := strings.TrimSpace(e.note.Text)
				if s.Pill(c.Key("save"), "Save", btnPrimary, 44).Disabled(text == "" || m.busy != "").Clicked() {
					n := replyComment{Quote: e.note.Quote, Text: text}
					notes := slices.Clone(m.comments)
					if e.index < 0 {
						notes = append(notes, n)
					} else {
						notes[e.index] = n
					}
					if a.saveComments(e.route, notes) {
						a.comment = nil
						if t := a.talks[e.route.key()]; t != nil {
							t.reading = readingState{}
						}
					} else {
						e.warning = m.notice
					}
					c.Invalidate()
				}
			})
		})
	})
}
