package phone

import (
	"path"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/editor"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

const (
	reviewWide      = 700
	reviewFilesWide = 288
	reviewSpinAfter = 24
)

var (
	fontCode   = appui.Font{Size: 13, Line: 20, Weight: 400}
	fontGutter = appui.Font{Size: 11, Line: 20, Weight: 400}
	fontFile   = appui.Font{Size: 15, Line: 20, Weight: 500}
)

func (a *App) reviewRoom(c *ui.Context) float32 {
	w, _ := c.Size()
	_, right, _, left := c.SafeArea()
	w -= left + right
	if a.lay.Nav == appui.NavTabs {
		return w
	}
	if a.lay.Regions > 1 && !a.lay.Second.Empty() {
		return a.lay.Second.W
	}
	w -= appui.RailWidth
	if beside := w - a.lay.List - 1; a.lay.Regions > 1 && beside >= reviewWide {
		return beside
	}
	return w
}

func (a *App) reviewFills(c *ui.Context) bool {
	r := a.top()
	if r == nil || !reviewKind(r.Kind) || !a.lay.Second.Empty() {
		return false
	}
	w, _ := c.Size()
	_, right, _, left := c.SafeArea()
	return w-left-right-appui.RailWidth-a.lay.List-1 < reviewWide
}

func (a *App) reviewScreen(c *ui.Context, s *Style, r Route, alone bool) {
	st := a.reviewOf(r)
	st.r = r
	ag, _ := a.agentOf(r.Machine, r.Session, r.Window)
	a.loadReview(c, st)
	a.settleReview(st)
	title, sub := "Changes", r.Title+" · "+meta(r.Session, r.Machine)
	if r.N > 0 {
		title, sub = "Checkpoint "+itoa(r.N), r.Label
	}
	room := a.reviewRoom(c)
	wide := room >= reviewWide && !a.lay.Short
	if !a.tightTyping() {
		a.header(c, s, title, sub, alone, func() { a.reviewTools(c, s, st, room) })
		s.Hairline(c, 0)
	}
	ui.Column(c.Key("review-" + reviewKey(r))).Grow(1).Basis(0).Children(func() {
		switch {
		case st.why != nil:
			a.reviewSays(c, s, *st.why, func() { st.loaded, st.retryAt = false, time.Time{} })
			return
		case len(st.shown) == 0 && !st.loaded:
			a.reviewWaits(c, s, st)
			return
		case len(st.shown) == 0:
			w := whyNot{title: "No changes.", body: "The files are the same as in " + st.base + "."}
			if st.base == "" {
				w.body = "The agent did not change a file here."
			}
			a.reviewSays(c, s, w, nil)
			return
		}
		a.reviewBanner(c, s, st)
		if wide {
			ui.Row(c.Key("both")).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("files")).Width(reviewFilesWide).Shrink(0).Children(func() {
					s.Txt(c, st.total(), s.Type.Meta, s.Text2).FontFeatures("tnum").Wrap().Padding(12, 16, 8, 20)
					a.reviewFiles(c, s, st, &st.list, nil)
				})
				ui.Box(c).Width(1).Background(s.Line).Shrink(0)
				ui.Column(c.Key("file")).Grow(1).Basis(0).MinWidth(0).Children(func() { a.reviewFile(c, s, st, room-reviewFilesWide-1, true) })
			})
		} else {
			ui.Column(c.Key("file")).Grow(1).Basis(0).Children(func() { a.reviewFile(c, s, st, room, false) })
		}
		if !a.kbShown {
			a.reviewFoot(c, s, st, func() { a.sendNotes(st, ag) }, room, wide)
		}
	})
}

func (a *App) tightTyping() bool { return a.kbShown && a.lay.Short }

func (a *App) reviewTools(c *ui.Context, s *Style, st *reviewState, room float32) {
	if st.r.N == 0 {
		if m := a.machineOf(st.r.Machine); m == nil || !m.Up() {
			return
		}
		if s.IconButton(c.Key("again"), "refresh-cw", "Refresh", 48, true).Clicked() && !st.busy {
			st.loaded, st.retryAt = false, time.Time{}
			c.Invalidate()
		}
		return
	}
	var b ui.Element
	if room >= 560 {
		b = ui.ButtonBase(c.Key("restore")).Row().Height(48).Radius(24).PaddingX(16).Gap(8).AlignItems(ui.Center).Shrink(0).Background(s.Fill).Label("Restore this checkpoint").Children(func() {
			Icon(c, "rotate-ccw", 18, s.Text2)
			s.Txt(c, "Restore this checkpoint", fontNav, s.Text).SingleLine()
		})
	} else {
		b = s.IconButton(c.Key("restore"), "rotate-ccw", "Restore this checkpoint", 48, true)
	}
	if b.Clicked() {
		a.restore = &restoreAsk{r: st.r}
	}
}

func (st *reviewState) total() string {
	added, removed := 0, 0
	for _, f := range st.files {
		added += f.Added
		removed += f.Removed
	}
	words := count(len(st.files), "file")
	if st.truncated {
		words = "The first " + words
	}
	words += ", +" + itoa(added) + " -" + itoa(removed)
	if st.base != "" {
		words += ", against " + st.base
	}
	return words
}

func (a *App) reviewWaits(c *ui.Context, s *Style, st *reviewState) {
	m := a.machineOf(st.r.Machine)
	switch {
	case m == nil || !m.Up():
		a.reviewSays(c, s, whyNot{title: st.r.Machine + " is not connected.", body: "The changes show here when it connects again."}, nil)
	case st.failed != "" && !st.busy:
		a.reviewSays(c, s, whyNot{title: "The changes did not load.", body: st.failed}, func() { st.retryAt = time.Time{} })
	default:
		ui.Row(c).Fill().Center().Gap(10).Children(func() {
			ui.Spinner(c).Size(16, 16)
			s.Txt(c, "Loading the changes", s.Type.RowLine, s.Text2)
		})
	}
}

func (a *App) reviewSays(c *ui.Context, s *Style, w whyNot, again func()) {
	ui.Scroll(c.Key("why")).Grow(1).Basis(0).Children(func() {
		ui.Row(c).Justify(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MaxWidth(520).Padding(40, appui.PhoneMargin, 32, appui.PhoneMargin).Gap(12).Children(func() {
				s.Txt(c, w.title, fontCardT, s.Text).LetterSpacing(-0.3).Wrap()
				if w.body != "" {
					s.Txt(c, w.body, s.Type.RowLine, s.Text2).Wrap()
				}
				if len(w.setting) > 0 {
					a.settingBox(c, s, w)
				}
				if w.after != "" {
					s.Txt(c, w.after, s.Type.RowLine, s.Text2).Wrap()
				}
				if again == nil {
					return
				}
				ui.Row(c).Padding(12, 0, 0, 0).Children(func() {
					if s.Pill(c.Key("again"), "Try again", btnSecondary, 48).Clicked() {
						again()
						c.Invalidate()
					}
				})
			})
		})
	})
}

func (a *App) reviewBanner(c *ui.Context, s *Style, st *reviewState) {
	m := a.machineOf(st.r.Machine)
	switch {
	case m == nil || !m.Up():
		a.talkNote(c, s, st.r.Machine+" is not connected. You can read on and write notes.")
	case st.failed != "" && !st.loaded:
		a.talkNote(c, s, "The new changes did not load. The app tries again.")
	case st.notice != "":
		a.talkNote(c, s, st.notice)
	}
}

func fileState(f *review.File) string {
	switch f.Status {
	case review.StatusAdded, review.StatusUntracked:
		return "New"
	case review.StatusDeleted:
		return "Deleted"
	case review.StatusRenamed:
		return "Renamed"
	case statusGone:
		return "No changes now"
	}
	return ""
}

func fileLine(f *review.File) string {
	var parts []string
	if w := fileState(f); w != "" {
		parts = append(parts, w)
	}
	if dir := path.Dir(f.Path); dir != "." {
		parts = append(parts, shortPath(dir))
	}
	return strings.Join(parts, " · ")
}

func (s *Style) counts(c *ui.Context, f *review.File) {
	ui.Column(c).AlignItems(ui.End).Shrink(0).Children(func() {
		if f.Added > 0 {
			s.Txt(c, "+"+itoa(f.Added), s.Type.Meta, s.Ok).FontFeatures("tnum").SingleLine()
		}
		if f.Removed > 0 {
			s.Txt(c, "-"+itoa(f.Removed), s.Type.Meta, s.Err).FontFeatures("tnum").SingleLine()
		}
	})
}

func (a *App) noteCount(st *reviewState, name string) int {
	n := 0
	for _, x := range a.notes[reviewKey(st.r)].Notes {
		if name == "" || x.Path == name {
			n++
		}
	}
	return n
}

func (a *App) reviewFiles(c *ui.Context, s *Style, st *reviewState, list *ui.ListState, picked func()) {
	list.Key = func(i int) any { return st.shown[i].Path }
	ui.List(c.Key("list"), list, len(st.shown), func(i int) {
		f := &st.shown[i]
		row := ui.ButtonBase(c.Key("row")).Row().MinHeight(56).Margin(0, 8).Padding(8, 12).Gap(10).Radius(12).AlignItems(ui.Center).Label(f.Path)
		if f.Path == st.cur {
			row.Background(s.Fill2)
		}
		row.Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				clr := s.Text
				if f.Status == review.StatusDeleted || f.Status == statusGone {
					clr = s.Text2
				}
				s.Mono(c, path.Base(f.Path), appui.Font{Size: 14, Line: 20, Weight: 400}, clr).SingleLine().Ellipsis("...")
				if line := fileLine(f); line != "" {
					s.Txt(c, line, s.Type.Meta, s.Text3).SingleLine().Ellipsis("...")
				}
			})
			if n := a.noteCount(st, f.Path); n > 0 {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Label(count(n, "note")).Children(func() {
					Icon(c, "message-square", 14, s.Accent)
					s.Txt(c, itoa(n), s.Type.Meta, s.Accent).FontFeatures("tnum")
				})
			}
			s.counts(c, f)
		})
		if row.Clicked() {
			st.show(f.Path)
			if picked != nil {
				picked()
			}
		}
	}).FillHeight()
}

func (a *App) jumpSheet(c *ui.Context, s *Style, st *reviewState) {
	ui.Overlay(c, func() {
		w, h := c.Size()
		if ui.Box(c.Key("scrim")).Absolute().Left(0).Top(0).Size(w, h).Background(s.Scrim).Clicked() {
			a.jump = nil
		}
		sw := min(w, 560)
		top, _, bottom, _ := c.SafeArea()
		tall := min(h-top-12, 112+float32(len(st.shown))*56*a.zoomed(w)+20+bottom)
		sheet := ui.Column(c.Key("jump-sheet")).Absolute().Left((w-sw)/2).Bottom(0).Width(sw).Height(tall).
			Padding(10, 0, 12+bottom, 0).Background(s.Sheet).Radius(appui.SheetRadius, appui.SheetRadius, 0, 0)
		if !s.Dark {
			sheet.Shadow(0, -8, 40, -8, ui.RGBA(20, 20, 30, 0.18))
		} else {
			sheet.Border(1, s.Line)
		}
		if _, dy, ended := sheet.DragEnded(); ended && dy > 120 {
			a.jump = nil
		}
		sheet.Children(func() {
			ui.Row(c).Justify(ui.Center).Shrink(0).Children(func() {
				ui.Box(c).Size(36, 5).Radius(2.5).Background(s.Line2)
			})
			ui.Row(c).Padding(8, 8, 8, 20).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Column(c).Grow(1).Basis(0).Children(func() {
					s.Txt(c, "Jump to file", fontHeader, s.Text)
					s.Txt(c, st.total(), s.Type.Meta, s.Text2).FontFeatures("tnum").SingleLine().Ellipsis("...")
				})
				if s.IconButton(c.Key("close"), "x", "Close", 48, false).Clicked() {
					a.jump = nil
				}
			})
			ui.Column(c.Key("files")).Grow(1).Basis(0).Children(func() {
				a.reviewFiles(c, s, st, &st.jump, func() { a.jump = nil })
			})
		})
	})
}

func (a *App) zoomed(w float32) float32 {
	if w < largeTextWidth {
		return 1.1
	}
	return 1
}

func (a *App) openJump(st *reviewState) {
	a.jump = st
	if i := st.index(); i > 0 {
		st.jump.ScrollIntoView(i)
	}
}

func (a *App) step(st *reviewState, by int) {
	if i := st.index() + by; i >= 0 && i < len(st.shown) {
		st.show(st.shown[i].Path)
	}
}

func (a *App) stepButton(c *ui.Context, s *Style, st *reviewState, by int) {
	icon, label := "chevron-left", "Previous file"
	if by > 0 {
		icon, label = "chevron-right", "Next file"
	}
	to := st.index() + by
	b := s.IconButton(c.Key(label), icon, label, 48, true)
	if to < 0 || to >= len(st.shown) {
		b.Opacity(0.4).Disabled(true)
		return
	}
	if b.Clicked() {
		a.step(st, by)
	}
}

func (a *App) reviewFile(c *ui.Context, s *Style, st *reviewState, room float32, wide bool) {
	f := &st.shown[st.index()]
	if f.Truncated && len(f.Hunks) == 0 {
		a.loadReviewFile(st, f.Path)
	}
	ink := editor.DefaultTheme(c.Theme())
	v := st.view(f.Path)
	a.buildFile(st, v, f, s.Dark, ink)
	if v.want != nil {
		if i := v.row(*v.want); i >= 0 {
			v.list.ScrollTo(i, ui.Center)
		}
		v.want = nil
	}
	if !a.tightTyping() {
		a.fileHead(c, s, st, f, wide)
		s.Hairline(c, 0)
	}
	ui.Column(c.Key("body-" + f.Path)).Grow(1).Basis(0).Background(s.Pane).Children(func() {
		ui.List(c.Key("lines"), &v.list, len(v.rows), func(i int) {
			row := v.rows[i]
			switch row.kind {
			case rowHunk:
				a.hunkRow(c, s, &f.Hunks[row.h])
			case rowLine:
				a.lineRow(c, s, st, v, f, row, room)
			case rowNote:
				a.noteRow(c, s, st, v, f, row.note)
			case rowSay:
				a.sayRow(c, s, st, f)
			case rowNext:
				a.nextRow(c, s, st)
			case rowEnd:
				ui.Box(c).Height(reviewSpinAfter)
			}
		}).FillHeight()
	})
}

func (a *App) fileHead(c *ui.Context, s *Style, st *reviewState, f *review.File, wide bool) {
	inside := func(more bool) {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			s.Mono(c, path.Base(f.Path), fontFile, s.Text).SingleLine().Ellipsis("...")
			line := fileLine(f)
			if f.OldPath != "" && f.OldPath != f.Path {
				line = "Renamed from " + shortPath(f.OldPath)
			}
			if line != "" {
				s.Txt(c, line, s.Type.Meta, s.Text2).SingleLine().Ellipsis("...")
			}
		})
		s.counts(c, f)
		if more {
			Icon(c, "chevron-down", 18, s.Text3).Shrink(0)
		}
	}
	if wide {
		ui.Row(c.Key("head")).MinHeight(64).Padding(8, 12, 8, 20).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
			inside(false)
			ui.Box(c).Width(2)
			a.stepButton(c, s, st, -1)
			a.stepButton(c, s, st, 1)
		})
		return
	}
	ui.Row(c.Key("head")).Padding(0, 12, 0, 0).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		b := ui.ButtonBase(c.Key("jump")).Row().Grow(1).Basis(0).MinWidth(0).MinHeight(60).Padding(8, 8, 8, 20).Gap(10).AlignItems(ui.Center).Label("Jump to file. This is " + f.Path).Children(func() { inside(true) })
		if b.Clicked() {
			a.openJump(st)
		}
		if a.lay.Short {
			a.stepButton(c, s, st, -1)
			a.stepButton(c, s, st, 1)
		}
	})
}

func (a *App) reviewFoot(c *ui.Context, s *Style, st *reviewState, send func(), room float32, wide bool) {
	have := a.notes[reviewKey(st.r)]
	ready := len(have.ready())
	nav := !wide && !a.lay.Short && len(st.shown) > 1
	if ready == 0 && !nav {
		return
	}
	open := len(have.Notes) - ready
	s.Hairline(c, 0)
	ui.Column(c.Key("foot")).Padding(10, 16, 10, 16).Gap(10).Shrink(0).Children(func() {
		if ready > 0 && open > 0 {
			s.Txt(c, "You did not save "+count(open, "note")+". Send leaves "+map[bool]string{true: "it", false: "them"}[open == 1]+" here.", s.Type.Meta, s.Text2).Wrap()
		}
		tight := room < largeTextWidth
		button := func() {
			if ready == 0 {
				return
			}
			b := s.Pill(c.Key("send-notes"), "Send "+count(ready, "note"), btnPrimary, 48)
			if b.Clicked() {
				send()
			}
		}
		if ready > 0 && tight {
			button()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if nav {
				a.stepButton(c, s, st, -1)
				b := ui.ButtonBase(c.Key("where")).Height(48).Radius(24).PaddingX(12).Center().Label("Files").Children(func() {
					s.Txt(c, itoa(st.index()+1)+" of "+itoa(len(st.shown)), fontNav, s.Text2).FontFeatures("tnum").SingleLine()
				})
				if ready == 0 || tight {
					b.Grow(1)
				}
				if b.Clicked() {
					a.openJump(st)
				}
				a.stepButton(c, s, st, 1)
			} else if !tight {
				s.Txt(c, "Your notes stay on this device until you send them.", s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
			}
			if !tight {
				if nav && ready > 0 {
					ui.Box(c).Grow(1)
				}
				button()
			}
		})
	})
}

func hunkWords(h *review.Hunk) string {
	from, n, words := h.NewStart, h.NewLines, "Line"
	if n == 0 {
		from, n, words = h.OldStart, h.OldLines, "Removed line"
	}
	if n <= 1 {
		return words + " " + itoa(from)
	}
	return words + "s " + itoa(from) + " to " + itoa(from+n-1)
}

func (a *App) hunkRow(c *ui.Context, s *Style, h *review.Hunk) {
	ui.Row(c).MinHeight(36).Padding(8, 20).Gap(12).AlignItems(ui.Center).Background(s.Well).Children(func() {
		s.Txt(c, hunkWords(h), s.Type.Meta, s.Text2).FontFeatures("tnum").SingleLine().Shrink(0)
		if _, rest, ok := strings.Cut(strings.TrimPrefix(h.Header, "@@"), "@@"); ok && strings.TrimSpace(rest) != "" {
			s.Mono(c, strings.TrimSpace(rest), fontGutter, s.Text3).SingleLine().Ellipsis("...").Grow(1).Basis(0).MinWidth(0)
		}
	})
}

func lineWords(l review.Line) string {
	switch l.Op {
	case review.OpAdd:
		return "Added line " + itoa(l.New)
	case review.OpDelete:
		return "Removed line " + itoa(l.Old)
	}
	return "Line " + itoa(l.New)
}

func (a *App) lineRow(c *ui.Context, s *Style, st *reviewState, v *fileView, f *review.File, row reviewRow, room float32) {
	l := f.Hunks[row.h].Lines[row.l]
	tint, edge := ui.Color{}, ui.Color{}
	sign, signClr := " ", s.Text3
	switch l.Op {
	case review.OpAdd:
		tint, edge, sign, signClr = s.Ok.Alpha(0.10), s.Ok.Alpha(0.10), "+", s.Ok
	case review.OpDelete:
		tint, edge, sign, signClr = s.Err.Alpha(0.10), s.Err.Alpha(0.10), "-", s.Err
	}
	if v.marked && v.mark == row.reviewRowKey {
		edge = s.Accent.Alpha(0.35)
	}
	num := float32(v.digits)*6.8 + 8
	b := ui.ButtonBase(c.Key("line")).Row().AlignItems(ui.Stretch).Background(tint).Label(lineWords(l) + ": " + l.Text)
	if b.Pressed() {
		b.Background(s.Fill2)
	}
	b.Children(func() {
		number := func(n int) {
			words := ""
			if n > 0 {
				words = itoa(n)
			}
			s.Mono(c, words, fontGutter, s.Text3).Width(num).Shrink(0).TextAlign(ui.End).SingleLine()
		}
		ui.Row(c).Padding(2, 6, 2, 2).Shrink(0).Background(edge).AlignItems(ui.Start).Children(func() {
			if room < largeTextWidth {
				_, n := lineSide(l)
				number(n)
				return
			}
			number(l.Old)
			number(l.New)
		})
		s.Mono(c, sign, fontCode, signClr).Width(18).Padding(2, 0).Shrink(0).TextAlign(ui.Center)
		ui.RichText(c, v.spans[row.h][row.l]...).Font(MonoFont).FontSize(fontCode.Size).FixedLineHeight(fontCode.Line).Padding(2, 12, 2, 0).Wrap().Grow(1).Basis(0).MinWidth(0)
	})
	if b.Clicked() {
		a.startNote(st, f, l)
	}
}

func (a *App) sayRow(c *ui.Context, s *Style, st *reviewState, f *review.File) {
	asked := st.asked[f.Path]
	ui.Column(c).Padding(24, 20).Gap(14).AlignItems(ui.Start).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if f.Truncated && asked == reviewFileLoad {
				ui.Spinner(c).Size(16, 16)
			}
			s.Txt(c, fileSays(f, asked), s.Type.RowLine, s.Text2).Wrap().Grow(1).Basis(0)
		})
		switch {
		case f.Truncated && asked == reviewFileFail:
			if s.Pill(c.Key("again"), "Try again", btnSecondary, 48).Clicked() {
				st.asked[f.Path] = 0
				st.fileRev++
				c.Invalidate()
			}
		case f.Truncated && asked == reviewFileDone:
			if s.Pill(c.Key("terminal"), "Open terminal", btnSecondary, 48).Clicked() {
				r := st.r
				a.Open(Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness}, false)
			}
		}
	})
}

func (a *App) nextRow(c *ui.Context, s *Style, st *reviewState) {
	next := &st.shown[st.index()+1]
	b := ui.ButtonBase(c.Key("next")).Row().MinHeight(60).Margin(16, 16, 20, 16).Padding(10, 14, 10, 16).Gap(10).Radius(14).Border(1, s.Line2).AlignItems(ui.Center).Label("Go to " + next.Path).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			s.Txt(c, "Next file", s.Type.Meta, s.Text3)
			s.Mono(c, path.Base(next.Path), appui.Font{Size: 14, Line: 20, Weight: 400}, s.Text).SingleLine().Ellipsis("...")
		})
		Icon(c, "arrow-right", 18, s.Text2).Shrink(0)
	})
	if b.Clicked() {
		a.step(st, 1)
	}
}

func noteWords(n review.Note) string {
	if n.Side == review.SideOld {
		return "Note on removed line " + itoa(n.Line)
	}
	return "Note on line " + itoa(n.Line)
}

func (a *App) noteRow(c *ui.Context, s *Style, st *reviewState, v *fileView, f *review.File, id string) {
	have := a.notes[reviewKey(st.r)]
	i := have.find(id)
	if i < 0 {
		return
	}
	n := have.Notes[i]
	low := float32(12)
	if n.Editing && a.tightTyping() {
		low = 4
	}
	ui.Row(c.Key("note")).Justify(ui.Start).Padding(low-4, 12, low, 12).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MaxWidth(640).Radius(16).Border(1, s.Line2).Background(s.Raised).Children(func() {
			if n.Editing {
				a.noteEditor(c, s, st, v, f, n)
			} else {
				a.noteCard(c, s, st, n)
			}
		})
	})
}

func (a *App) oldLine(c *ui.Context, s *Style, n review.Note, gone bool) {
	if !n.Outdated && !gone {
		return
	}
	ui.Column(c).Padding(0, 16, 10, 16).Gap(6).Children(func() {
		s.Txt(c, "This line changed after you wrote the note. The line was:", s.Type.Meta, s.Text2).Wrap()
		if strings.TrimSpace(n.Quote) != "" {
			s.Mono(c, n.Quote, fontCode, s.Text2).Wrap().MaxLines(3).Ellipsis("...")
		}
	})
}

func (a *App) noteCard(c *ui.Context, s *Style, st *reviewState, n reviewNote) {
	ui.Row(c).Padding(14, 16, 6, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		Icon(c, "message-square", 16, s.Accent).Shrink(0)
		s.Txt(c, noteWords(n.Note), s.Type.Section, s.Text2).FontFeatures("tnum").SingleLine().Ellipsis("...").Grow(1).Basis(0).MinWidth(0)
		s.Txt(c, "Not sent", s.Type.Meta, s.Text3).SingleLine().Shrink(0)
	})
	a.oldLine(c, s, n.Note, st.gone(n.Path))
	s.Txt(c, n.Text, s.Type.RowLine, s.Text).Wrap().Padding(0, 16, 4, 16)
	ui.Row(c).Padding(0, 4, 4, 4).Justify(ui.End).Children(func() {
		label := "Delete"
		if st.arm == "del-"+n.ID {
			label = "Press again to delete"
		}
		if s.Pill(c.Key("delete"), label, btnDanger, 48).Clicked() {
			if st.arm == "del-"+n.ID {
				a.removeNote(st, n.ID)
			} else {
				st.arm = "del-" + n.ID
			}
		}
		if s.Pill(c.Key("edit"), "Edit", btnGhost, 48).Clicked() {
			a.editNote(st, n)
		}
	})
}

func (st *reviewState) gone(name string) bool {
	for i := range st.shown {
		if st.shown[i].Path == name {
			return st.shown[i].Status == statusGone
		}
	}
	return true
}

func (a *App) noteEditor(c *ui.Context, s *Style, st *reviewState, v *fileView, f *review.File, n reviewNote) {
	d := a.draft(draftNote + n.ID)
	gone := n.Outdated || st.gone(n.Path)
	size := len(review.CleanText(*d))
	save := func() {
		b := s.Pill(c.Key("save"), "Save note", btnPrimary, 48)
		if size == 0 || size > review.TextMax {
			b.Opacity(0.4)
		} else if b.Clicked() {
			a.saveNote(st, n.ID)
		}
	}
	tight := a.tightTyping()
	if !gone {
		lines, at := noteContext(f, n.Note)
		ui.Row(c.Key("title")).Padding(4, 4, 0, 16).AlignItems(ui.Center).Children(func() {
			s.Txt(c, noteWords(n.Note), s.Type.Section, s.Text2).FontFeatures("tnum").Wrap().Grow(1).Basis(0).MinWidth(0)
			if at > 0 && s.IconButton(c.Key("up"), "chevron-up", "Move the note up", 48, false).Clicked() {
				a.moveNote(st, n, lines[at-1])
			}
			if at+1 < len(lines) && s.IconButton(c.Key("down"), "chevron-down", "Move the note down", 48, false).Clicked() {
				a.moveNote(st, n, lines[at+1])
			}
		})
		if !tight {
			ui.Column(c.Key("context")).Margin(0, 12, 10, 12).Children(func() {
				for i := max(0, at-1); i <= min(len(lines)-1, at+1); i++ {
					l := lines[i]
					_, number := lineSide(l)
					row := ui.Row(c).Padding(2, 4).Gap(8)
					ink := s.Text3
					if i == at {
						row.Background(s.Sel).Radius(4)
						ink = s.Text
					}
					row.Children(func() {
						s.Mono(c, itoa(number), fontGutter, ink).Shrink(0)
						code := s.Mono(c, l.Text, fontCode, ink).Grow(1).Basis(0).MinWidth(0).Ellipsis("...")
						if i == at {
							code.Wrap().MaxLines(3)
						} else {
							code.SingleLine()
						}
					})
				}
			})
		}
	} else if !tight {
		a.oldLine(c, s, n.Note, st.gone(n.Path))
	}
	field := ui.Row(c.Key("field")).PaddingX(12).Gap(8).AlignItems(ui.End)
	lines := 2
	if tight {
		field.Padding(4)
		lines = 1
	}
	field.Children(func() {
		box := ui.TextAreaBase(c.Key("text"), d).Label("Note").Placeholder("Say what to change").PlaceholderColor(s.Text3).Padding(12, 14).Radius(14).Background(s.Well).
			Font(UIFont).FontSize(16).FixedLineHeight(22).TextColor(s.Text).Lines(lines, 8).Autocorrect(true).Grow(1).Basis(0).MinWidth(0)
		if tight {
			save()
		}
		if st.focus == n.ID {
			v.typed = typedNote{}
			box.Focus()
			st.focus = ""
		}
		if now := (typedNote{n.ID, len(*d), a.kbShown}); box.Focused() && now != v.typed {
			v.typed = now
			v.list.ScrollIntoView(v.row(reviewRowKey{kind: rowNote, note: n.ID}))
			c.Invalidate()
		}
	})
	if over := size - review.TextMax; over > 0 {
		s.Txt(c, "This note is too long. Remove "+count(over, "character")+".", s.Type.Meta, s.Err).Wrap().Padding(8, 16, 0, 16)
	}
	if tight {
		return
	}
	ui.Row(c.Key("buttons")).Padding(10, 12, 12, 12).Gap(8).Justify(ui.End).Wrap().Children(func() {
		label := "Cancel"
		if words := strings.TrimSpace(*d); words != "" && words != n.Text {
			label = "Discard"
		}
		if st.arm == "drop-"+n.ID {
			label = "Press again to discard"
		}
		if s.Pill(c.Key("cancel"), label, btnGhost, 48).Clicked() {
			a.leaveNote(st, n)
		}
		save()
	})
}
