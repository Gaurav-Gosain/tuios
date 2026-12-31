package phone

import (
	"path"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

const (
	reviewWide      = 700
	firstReviewRows = 6
	reviewFilesWide = 288
	noteWide        = 640
)

var fontGutter = appui.Font{Size: 12, Line: fontCode.Line, Weight: 400}

type reviewFace int

const (
	reviewReads reviewFace = iota
	reviewWhy
	reviewAway
	reviewFailed
	reviewEmpty
	reviewShows
)

func (a *App) reviewFaceOf(st *reviewState) reviewFace {
	switch {
	case a.reviewGate(st.r) != nil || st.why != nil:
		return reviewWhy
	case len(st.shown) > 0:
		return reviewShows
	case st.loaded:
		return reviewEmpty
	case !a.isUp(st.r.Machine):
		return reviewAway
	case st.failed != "":
		return reviewFailed
	}
	return reviewReads
}

func (a *App) changesPage(r Route) {
	st := a.reviewOf(r)
	a.followReview(st)
	a.changesHead(st)
	body := column(s.Grow(1), s.Basis(0), s.MinHeight(0))
	size := body.Size()
	wide := func() bool {
		if w := size.Get().Width; w > 0 {
			return w >= reviewWide
		}
		return a.wide()
	}
	body.Children(func() {
		ui.DynamicOn(func() reviewFace { a.on(); return a.reviewFaceOf(st) }, func(f reviewFace) {
			switch f {
			case reviewReads:
				column(s.PaddingX(margin)).Children(a.loadingLine)
			case reviewWhy:
				w := a.reviewGate(st.r)
				if w == nil {
					w = st.why
				}
				a.reviewSays(st, *w, true)
			case reviewAway:
				a.reviewSays(st, whyNot{title: st.r.Machine + " is not connected.", body: "The changes show here when it connects again."}, false)
			case reviewFailed:
				a.reviewSays(st, whyNot{title: "The changes did not load.", body: st.failed}, true)
			case reviewEmpty:
				w := whyNot{title: "No changes.", body: "The files are the same as in " + st.base + "."}
				if st.base == "" {
					w.body = "The agent did not change a file here."
				}
				a.reviewSays(st, w, false)
			case reviewShows:
				ui.DynamicOn(wide, func(wide bool) {
					if !wide {
						a.changedFile(st, false)
						return
					}
					ui.Row().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
						column(s.Width(reviewFilesWide), s.NoShrink(true)).Children(func() {
							txt(func() string { a.on(); return st.total() }, font.Small, tone.Text2).Style(tabular, s.Padding(4, 16, 8, 22))
							a.changedFiles(st, nil).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.PaddingBottom(16))
						})
						column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() { a.changedFile(st, true) })
					})
				})
				a.reviewNotice(st)
				a.reviewFoot(st, wide)
			}
		})
	})
	a.jumpSheet(st)
	a.noteSheet(st)
}

func (a *App) changesHead(st *reviewState) {
	r := st.r
	title, sub := "Changes", func() string { a.on(); return a.nameAt(r) + ", " + meta(r.Session, r.Machine) }
	if r.N > 0 {
		title, sub = "Checkpoint "+itoa(r.N), fixed(r.Label)
	}
	a.smallHead(fixed(title), sub, func() {
		if r.N == 0 {
			ui.Show(func() bool { a.on(); return a.isUp(r.Machine) && a.reviewGate(r) == nil }, func() {
				iconButton("refresh-cw", "Refresh", func() { a.reloadReview(st) }).Disabled(func() bool { a.on(); return st.busy })
			})
			return
		}
		iconButton("rotate-ccw", "Restore this checkpoint", func() {
			a.askRestore(r, checkpoint{N: r.N, Label: r.Label}, func() { a.change(func() { st.loaded = false }) })
		})
	})
}

func (a *App) smallHead(title, sub func() string, buttons func()) {
	row(s.Gap(4), s.MinHeight(64), s.NoShrink(true), s.Padding(4, 12, 4, 8)).Children(func() {
		iconButton("chevron-left", "Back", func() { a.back() })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			txt(title, font.Header, tone.Text).Role(ui.RoleHeading)
			ui.Show(func() bool { return sub() != "" }, func() { line(sub, font.Line, tone.Text2) })
		})
		if buttons != nil {
			buttons()
		}
	})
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

func (a *App) reviewSays(st *reviewState, w whyNot, again bool) {
	var try func()
	if again && !w.grant {
		try = func() { a.change(func() { st.why, st.failed, st.loaded, st.waits = nil, "", false, false }) }
	}
	a.sayWhy(w, try, func() {
		if w.grant && len(w.missing) > 0 && a.Hooks.AskAccess != nil {
			row(s.PaddingTop(12)).Children(func() {
				button("Ask "+st.r.Machine, lookMain, func() { go a.requestAccess(st.r.Machine, w.missing) })
			})
		}
	})
}

func (a *App) reviewNotice(st *reviewState) {
	words := func() string {
		a.on()
		switch {
		case !a.isUp(st.r.Machine):
			return st.r.Machine + " is not connected. You can read on and write notes."
		case st.failed != "" && !st.loaded:
			return "The new changes did not load. The app tries again."
		}
		return st.notice
	}
	ui.Show(func() bool { return words() != "" }, func() {
		column(s.NoShrink(true), s.Padding(0, margin, 8, margin)).Children(func() {
			txt(words, font.Line, tone.Text2).Role(ui.RoleStatus).Style(s.Padding(10, 14), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well))
		})
	})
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

func changeCounts(f fileFace, inline bool) {
	counts := column(s.Align(s.End), s.NoShrink(true))
	if inline {
		counts.Style(s.Direction(s.Horizontal), s.Gap(4))
	}
	counts.Children(func() {
		draw := func(sign string, n int, ink s.Color) {
			if n <= 0 {
				return
			}
			label := txt(sign+itoa(n), font.Small, ink).Style(tabular)
			if inline {
				label.Style(s.FontWeight(600), s.Padding(4, 8), s.Radius(8), s.Background(ink.Alpha(.10)))
			}
		}
		draw("+", f.added, tone.Ok)
		draw("-", f.removed, tone.Err)
	})
}

type fileFace struct {
	path, line     string
	added, removed int
	notes          int
	quiet, renamed bool
}

func (a *App) fileFaces(st *reviewState) []fileFace {
	out := make([]fileFace, len(st.shown))
	have := a.notes[reviewKey(st.r)].Notes
	for i := range st.shown {
		f := &st.shown[i]
		out[i] = fileFace{path: f.Path, line: fileLine(f), added: f.Added, removed: f.Removed, quiet: f.Status == review.StatusDeleted || f.Status == statusGone}
		for _, n := range have {
			if n.Path == f.Path {
				out[i].notes++
			}
		}
	}
	return out
}

func (a *App) changedFiles(st *reviewState, picked func()) *ui.ListElement[fileFace, string] {
	rows := ui.NewMemoFunc(func() []fileFace { a.on(); return a.fileFaces(st) }, slices.Equal)
	return ui.List(rows, func(f fileFace) string { return f.path }, func(f fileFace, _ ui.ListRow) {
		here := func() bool { a.on(); return st.cur == f.path }
		face := func() {
			ui.Show(here, func() {
				ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(12), s.Bottom(12), s.Width(3), s.Radius(2), s.Background(tone.Accent))
				Icon("file-text", 20, tone.Accent)
			}, func() { Icon("file-text", 20, tone.Text2) })
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				clr := tone.Text
				if f.quiet {
					clr = tone.Text2
				}
				pathLine(path.Base(f.path), font.Name, clr)
				if f.line != "" {
					pathLine(f.line, font.Small, tone.Text2)
				}
			})
			if f.notes > 0 {
				row(s.Gap(4), s.NoShrink(true)).Children(func() {
					Icon("message-square", 15, tone.Accent)
					txt(itoa(f.notes), font.Small, tone.Accent).Style(tabular)
				})
			}
			changeCounts(f, false)
		}
		label := f.path
		if f.notes > 0 {
			label += ", " + count(f.notes, "note")
		}
		el := tap(label, func() {
			a.showFile(st, f.path)
			if picked != nil {
				picked()
			}
		}).AccessSelected(here).Style(s.Position(s.Relative), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(64), s.Margin(0, 8), s.Padding(8, 12), s.Radius(12), s.Background(func() s.Color {
			if here() {
				return tone.Accent.Alpha(0.10)
			}
			return s.Transparent
		})).Children(face)
		a.onHold(el, f.path, func() { row(s.Gap(12), s.MinHeight(64), s.Padding(8, 12)).Children(face) }, func() []act {
			return []act{{icon: "copy", name: "Copy the path", run: func() { a.copy(f.path) }}}
		})
	}).EstimatedRowHeight(64)
}

func (a *App) jumpSheet(st *reviewState) {
	a.sheetAs(st.jump, "Jump to file", fixed("Jump to file"), 0.86, func() {
		txt(func() string { a.on(); return st.total() }, font.Line, tone.Text2).Style(tabular, s.MarginTop(-12))
		a.changedFiles(st, func() { st.jump.Set(false) }).MadeWhileShown(func(fileFace) bool { return true }).Style(s.MarginX(-22))
	})
}

func (a *App) fileStep(st *reviewState, by int) {
	icon, label := "chevron-left", "Previous file"
	if by > 0 {
		icon, label = "chevron-right", "Next file"
	}
	iconButton(icon, label, func() { a.stepFile(st, by) }).Disabled(func() bool {
		a.on()
		to := st.index() + by
		return to < 0 || to >= len(st.shown)
	})
}

func (a *App) changedFile(st *reviewState, wide bool) {
	showAll := entryReady()
	ui.DynamicOn(func() string { a.on(); return st.cur }, func(name string) {
		if name == "" {
			return
		}
		a.changedFileHead(st, name, wide)
		v := st.view(name)
		restoring := v.want != nil || ui.Untrack(v.place.Y) > 0
		rows := ui.NewMemoFunc(func() []reviewRow {
			a.on()
			lines := a.fileRows(st, name)
			if !restoring && !showAll() && len(lines) > firstReviewRows {
				return lines[:firstReviewRows]
			}
			return lines
		}, slices.Equal)
		pick := ui.NewSignal(reviewRowKey{})
		ui.Watch(func() int { a.on(); return st.rev }, func(_, _ int) { pick.Set(reviewRowKey{}) })
		var list *ui.ListElement[reviewRow, reviewRowKey]
		in := column(s.Grow(1), s.Basis(0), s.MinHeight(0))
		width := in.Size()
		narrow := func() bool { w := width.Get().Width; return w > 0 && w < reviewWide*0.6 }
		in.Children(func() {
			list = ui.List(rows, func(x reviewRow) reviewRowKey { return x.reviewRowKey }, func(x reviewRow, _ ui.ListRow) {
				f := st.file(name)
				if f == nil {
					return
				}
				switch x.kind {
				case rowHunk:
					hunkRow(&f.Hunks[x.h])
				case rowLine:
					a.lineRow(st, v, f, x, narrow, pick)
				case rowNote:
					a.noteRow(st, x.note)
				case rowSay:
					a.sayRow(st, f)
				case rowNext:
					a.nextRow(st, x.note)
				case rowEnd:
					ui.Box().Style(s.Height(32))
				}
			}).EstimatedRowHeight(fontCode.Line + 2).Overscan(0)
			list.Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
			trackTransient(list.Element, v.place, false)
			a.pageEdges(list.Element, v.place)
		})
		a.linePicker(st, name, rows.Get, pick, list)
		ui.Watch(func() reviewRowKey {
			a.on()
			if v.want == nil || len(rows.Get()) == 0 {
				return reviewRowKey{}
			}
			return *v.want
		}, func(k, _ reviewRowKey) {
			if k == (reviewRowKey{}) {
				return
			}
			v.want = nil
			if i := slices.IndexFunc(ui.Untrack(rows.Get), func(x reviewRow) bool { return x.reviewRowKey == k }); i >= 0 {
				var align s.Alignment
				if k.kind != rowNote {
					align = s.Center
				}
				list.ScrollTo(i, align)
			}
		})
	})
}

func (a *App) changedFileHead(st *reviewState, name string, wide bool) {
	face := func() fileFace {
		a.on()
		f := st.file(name)
		if f == nil {
			return fileFace{path: name}
		}
		out := fileFace{path: name, line: fileLine(f), added: f.Added, removed: f.Removed}
		if f.OldPath != "" && f.OldPath != f.Path {
			out.renamed = true
			out.line = "Renamed from " + shortPath(f.OldPath)
		}
		return out
	}
	inside := func() {
		group := row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(12))
		size := group.Size()
		room := func() bool { return size.Get().Width >= 276 && a.scale() < largeText }
		group.Children(func() {
			ui.DynamicOn(face, func(f fileFace) {
				ui.Show(func() bool {
					return room() && max(f.added, f.removed) < 1000 && !f.renamed
				}, func() {
					row(s.Size(s.Px(40)), s.Background(tone.Accent.Alpha(.10)), s.Radius(12), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						Icon("file-text", 22, tone.Accent)
					})
				})
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
					pathLine(path.Base(f.path), font.Name, tone.Text)
					if f.line != "" {
						pathLine(f.line, font.Small, tone.Text2)
					}
				})
				ui.DynamicOn(func() bool { return room() && max(f.added, f.removed) < 1000 }, func(inline bool) { changeCounts(f, inline) })
			})
		})
	}
	look := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(64), s.NoShrink(true))
	if wide {
		ui.Row().Style(look, s.Padding(4, 12, 4, 16)).Children(func() {
			inside()
			row(s.NoShrink(true)).Children(func() {
				a.fileStep(st, -1)
				a.fileStep(st, 1)
			})
		})
		return
	}
	tap("Jump to file. This is "+name, func() { st.jump.Set(true) }).Style(look, s.Margin(0, margin, 8, margin), s.Padding(8, 12), s.Radius(16), s.Background(tone.Raised)).Children(func() {
		inside()
		Icon("chevron-down", 20, tone.Accent)
	})
}

const footRoom = 380

func (a *App) reviewFoot(st *reviewState, wide func() bool) {
	have := func() (ready, open int) {
		a.on()
		n := a.notes[reviewKey(st.r)]
		ready = len(n.ready())
		return ready, len(n.Notes) - ready
	}
	ready := func() int { n, _ := have(); return n }
	nav := func() bool { a.on(); return !wide() && len(st.shown) > 1 }
	safe, size := ui.Current().SafeArea(), ui.Current().Size()
	tight := func() bool { return a.scale() >= largeText || size.Get().Width < footRoom }
	ui.Show(func() bool { return nav() || ready() > 0 }, func() {
		column(s.NoShrink(true), s.Gap(8), s.Padding(10, margin, 0, margin), s.PaddingBottom(func() float32 {
			if safe.Get().Bottom > 0 {
				return 8
			}
			return 14
		})).Children(func() {
			ui.Show(func() bool { n, open := have(); return n > 0 && open > 0 }, func() {
				txt(func() string {
					_, open := have()
					return "You did not save " + count(open, "note") + ". Send leaves " + plural(open, "it", "them")[len(itoa(open))+1:] + " here."
				}, font.Small, tone.Text2)
			})
			ui.Show(func() bool { return ready() > 0 && !nav() && a.scale() < hugeText }, func() {
				txt("Your notes stay on this device until you send them.", font.Small, tone.Text2)
			})
			row(s.Gap(8), s.Wrap(tight), s.Justify(s.End)).Children(func() {
				ui.Show(nav, func() {
					row(s.Grow(1), s.Justify(s.Center), s.Radius(16), s.Background(tone.Raised), s.MinWidth(func() s.Length {
						if tight() {
							return s.Fill
						}
						return s.Px(0)
					})).Children(func() {
						a.fileStep(st, -1)
						tap("Files", func() { st.jump.Set(true) }).Style(s.Grow(1), s.MinHeight(48), s.Radius(12), s.PaddingX(8), s.Align(s.Center), s.Justify(s.Center), s.Direction(s.Horizontal), s.Gap(8)).Children(func() {
							ui.Show(func() bool { return ready() == 0 && a.scale() < largeText }, func() { Icon("folder", 18, tone.Accent) })
							txt(func() string { a.on(); return itoa(st.index()+1) + " of " + itoa(len(st.shown)) }, font.Line, tone.Accent).Style(tabular, s.NoWrap(true), s.FontWeight(600))
						})
						a.fileStep(st, 1)
					})
				})
				ui.Show(func() bool { return ready() > 0 }, func() {
					button(func() string { return "Send " + count(ready(), "note") }, lookMain, func() { a.sendNotes(st) }).Style(s.Grow(func() float32 {
						if wide() {
							return 0
						}
						return 1
					}))
				})
			})
		})
	})
}

func hunkRange(h *review.Hunk) string {
	from, n, words := h.NewStart, h.NewLines, "Line"
	if n == 0 {
		from, n, words = h.OldStart, h.OldLines, "Removed line"
	}
	if n <= 1 {
		return words + " " + itoa(from)
	}
	return words + "s " + itoa(from) + " to " + itoa(from+n-1)
}

func hunkRow(h *review.Hunk) {
	row(s.MinHeight(40), s.Padding(8, margin), s.Gap(12), s.Background(tone.Accent.Alpha(.08))).Children(func() {
		txt(hunkRange(h), font.Small, tone.Accent).Style(tabular, s.FontWeight(600), s.Shrink(1), s.MinWidth(0))
		if _, rest, ok := strings.Cut(strings.TrimPrefix(h.Header, "@@"), "@@"); ok && strings.TrimSpace(rest) != "" {
			mono(strings.TrimSpace(rest), fontGutter, tone.Text2).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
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

func (a *App) linePicker(st *reviewState, name string, rows func() []reviewRow, pick *ui.Signal[reviewRowKey], list *ui.ListElement[reviewRow, reviewRowKey]) {
	current := ui.NewMemo(func() int {
		key := pick.Get()
		if key.kind != rowLine {
			return -1
		}
		return slices.IndexFunc(rows(), func(x reviewRow) bool { return x.reviewRowKey == key })
	})
	adjacent := func(step int) int {
		all := rows()
		if i := current.Get(); i >= 0 {
			for j := i + step; j >= 0 && j < len(all); j += step {
				if all[j].kind == rowLine {
					return j
				}
			}
		}
		return -1
	}
	clear := func() { pick.Set(reviewRowKey{}) }
	ui.Show(func() bool { return current.Get() >= 0 }, func() {
		ui.Shortcut(0, ui.KeyBack, clear)
		ui.Shortcut(0, ui.KeyEscape, clear)
		move := func(icon, label string, by int) {
			iconButton(icon, label, func() {
				if j := adjacent(by); j >= 0 {
					pick.Set(rows()[j].reviewRowKey)
				}
			}).Disabled(func() bool { return adjacent(by) < 0 })
		}
		ui.Watch(current.Get, func(i, _ int) {
			if i >= 0 {
				afterFrame(func() {
					if current.Peek() == i {
						list.ScrollTo(i, 0)
					}
				})
			}
		})
		write := func() {
			i, f := current.Peek(), st.file(name)
			if i < 0 || f == nil {
				return
			}
			x := rows()[i]
			clear()
			a.startNote(st, f, f.Hunks[x.h].Lines[x.l])
		}
		row(s.NoShrink(true), s.Gap(4), s.Padding(6, 12), s.Background(tone.Raised)).Children(func() {
			iconButton("x", "Cancel selection", clear)
			move("chevron-up", "Previous line", -1)
			move("chevron-down", "Next line", 1)
			button("Write note", lookMain, write).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(6, 4), s.MinHeight(48)).Description(func() string {
				if i, f := current.Get(), st.file(name); i >= 0 && f != nil {
					x := rows()[i]
					return lineWords(f.Hunks[x.h].Lines[x.l])
				}
				return ""
			})
		})
	})
}

func (a *App) lineRow(st *reviewState, v *fileView, f *review.File, x reviewRow, narrow func() bool, pick *ui.Signal[reviewRowKey]) {
	l := f.Hunks[x.h].Lines[x.l]
	edge := s.Transparent
	if x.marked {
		edge = tone.Accent.Alpha(0.35)
	}
	face := diffFace{line: l, spans: v.spans[x.h][x.l], digits: v.digits, edge: edge, one: narrow}
	selected := func() bool { return pick.Get() == x.reviewRowKey }
	tint, _, _, ink := diffTone(l.Op)
	el := ui.ButtonBase().AccessSelected(selected).Label(lineWords(l)+": "+l.Text).OnClick(func() { pick.Set(x.reviewRowKey) }).Style(face.style(), s.Background(func() s.Color {
		if selected() {
			return tone.Accent.Alpha(.20)
		}
		return tint
	}), s.Pressed(s.Background(tone.Fill2)), s.Position(s.Relative)).Children(func() {
		face.draw()
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(3), s.Background(func() s.Color {
			if selected() {
				return tone.Accent
			}
			if l.Op == review.OpAdd || l.Op == review.OpDelete {
				return ink
			}
			return s.Transparent
		}))
	})
	a.onHold(el, lineWords(l), func() { ui.Row().Style(face.style()).Children(face.draw) }, func() []act {
		return []act{
			{icon: "message-square", name: "Write a note", run: func() { a.startNote(st, f, l) }},
			{icon: "copy", name: "Copy the line", run: func() { a.copy(l.Text) }},
		}
	})
}

func (a *App) sayRow(st *reviewState, f *review.File) {
	asked := st.asked[f.Path]
	column(s.Padding(24, margin), s.Gap(14), s.Align(s.Start)).Children(func() {
		row(s.Gap(10)).Children(func() {
			if f.Truncated && asked == reviewFileLoad {
				ui.Spinner().Style(s.Size(s.Px(16)))
			}
			txt(fileSays(f, asked), font.Line, tone.Text2).Style(s.Shrink(1), s.MinWidth(0))
		})
		switch {
		case f.Truncated && asked == reviewFileFail:
			button("Try again", lookPlain, func() {
				a.change(func() {
					st.asked[f.Path] = 0
					st.rev++
					a.settleReview(st)
				})
			})
		case f.Truncated && asked == reviewFileDone:
			button("Open terminal", lookPlain, func() { a.showTerminal(st.r) })
		}
	})
}

func (a *App) nextRow(st *reviewState, name string) {
	tap("Go to "+name, func() { a.stepFile(st, 1) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.MinHeight(60), s.Margin(16, 16, 24, 16), s.Padding(10, 16), s.Radius(18), s.Background(tone.Fill)).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			txt("Next file", font.Small, tone.Text2)
			mono(path.Base(name), font.Command, tone.Text).Style(shortLine())
		})
		Icon("arrow-right", 18, tone.Text2)
	})
}

func noteWords(n review.Note) string {
	if n.Side == review.SideOld {
		return "Note on removed line " + itoa(n.Line)
	}
	return "Note on line " + itoa(n.Line)
}

func (a *App) noteRow(st *reviewState, id string) {
	n, ok := a.reviewNoteAt(st, id)
	if !ok {
		return
	}
	row(s.Padding(8, 12, 12, 12), flows()).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(noteWide), s.Radius(16), s.Background(tone.Raised)).Children(func() {
			row(s.Padding(12, 16, 4, 16), s.Gap(8)).Children(func() {
				Icon("message-square", 16, tone.Accent)
				txt(noteWords(n.Note), font.Section, tone.Text2).Style(tabular, s.Grow(1), s.Basis(0), s.MinWidth(0))
				state := "Not sent"
				if n.Editing {
					state = "Not saved"
				}
				txt(state, font.Small, tone.Text2).Style(s.NoShrink(true), s.Padding(4, 8), s.Radius(8), s.Background(tone.Fill))
			})
			column(s.PaddingX(16)).Children(func() { oldLine(n.Note, n.Outdated || st.gone(n.Path)) })
			words := n.Text
			if n.Editing {
				words = a.draft(draftNote + id).Peek()
			}
			txt(words, font.Body, tone.Text).Style(s.Padding(0, 16, 4, 16)).Selectable()
			row(s.Justify(s.End), s.Wrap(true), s.Padding(0, 6, 6, 6)).Children(func() {
				if n.Editing {
					wellButton("Discard", func() { a.askDiscard(st, n) })
					wellButton("Go on writing", func() { a.editNote(st, n) })
					return
				}
				wellButton("Delete", func() { a.askDeleteNote(st, id) })
				wellButton("Edit", func() { a.editNote(st, n) })
			})
		})
	})
}

func oldLine(n review.Note, gone bool) {
	if !gone {
		return
	}
	column(s.PaddingBottom(10), s.Gap(6)).Children(func() {
		txt("This line changed after you wrote the note. The line was:", font.Small, tone.Text2)
		if strings.TrimSpace(n.Quote) != "" {
			mono(n.Quote, fontCode, tone.Text2).Style(s.MaxLines(3))
		}
	})
}

func (a *App) noteSheet(st *reviewState) {
	at := func() reviewNote {
		a.on()
		n, _ := a.reviewNoteAt(st, st.note)
		return n
	}
	ui.Watch(st.writes.Get, func(on, was bool) {
		if was && !on {
			a.closeNote(st, st.note)
		}
	})
	a.sheetOver(st.writes, "Write a note", func() string {
		if !st.writes.Get() {
			return "Note"
		}
		return a.editorTitle(at().Note)
	}, 0.9, func() (func(), func()) {
		id := st.note
		return func() { a.noteEditor(st, id) }, func() {}
	})
}

type quoteForm int

const (
	quoteAll quoteForm = iota
	quoteLine
	quoteNone
)

type noteSpace struct {
	quote *ui.Memo[quoteForm]
	text  *ui.Memo[float32]
}

func noteRoom(buttons func() float32, title func() string) noteSpace {
	size, safe, tight, scale := ui.Current().Size(), ui.Current().SafeArea(), tightOver(), textScale()
	rest := func() float32 {
		in, k := safe.Get(), scale()
		h := size.Get().Height - in.Top - in.Bottom - grabber - 48
		if !tight() {
			width := max(1, min(size.Get().Width, 560)-2*margin-60)
			head := ui.ShapeText(title(), s.Of(s.Font(UIFont), s.FontSize(font.Sheet.Size*k), s.FontWeight(font.Sheet.Weight)), width)
			h -= max(48, float32(min(3, len(head.Lines)))*font.Sheet.Line*k) + 16
		}
		return h - max(52, font.Button.Line*k+24, buttons()) - 16
	}
	filename := func() float32 { return font.Line.Line*scale() + 16 }
	quote := ui.NewMemo(func() quoteForm {
		k := scale()
		switch h := rest() - filename(); {
		case tight() || h < max(48, font.Body.Line*k+24)+80:
			return quoteNone
		case h < max(84, 2*font.Body.Line*k+24)+16+max(108, 5*fontCode.Line*k+24):
			return quoteLine
		}
		return quoteAll
	})
	return noteSpace{quote, ui.NewMemo(func() float32 {
		h, k := rest(), scale()
		switch quote.Get() {
		case quoteAll:
			h -= filename() + max(108, 5*fontCode.Line*k+24) + 16
		case quoteLine:
			h -= filename() + 80
		}
		line := font.Body.Line * k
		lines := min(8, int((h-24)/line))
		return max(48, min(h, float32(max(1, lines))*line+24))
	})}
}

func (a *App) editorTitle(n review.Note) string {
	if a.scale() >= hugeText && a.width() < 480 && n.Side != review.SideOld {
		return "Line " + itoa(n.Line)
	}
	return noteWords(n)
}

func (a *App) noteEditor(st *reviewState, id string) {
	d := a.draft(draftNote + id)
	buttons := ui.NewSignal(float32(0))
	room := noteRoom(buttons.Get, func() string {
		a.on()
		n, _ := a.reviewNoteAt(st, id)
		return a.editorTitle(n.Note)
	})
	type spot struct {
		line, at int
		side     string
		gone     bool
	}
	where := func() spot {
		a.on()
		n, ok := a.reviewNoteAt(st, id)
		f := st.file(n.Path)
		if !ok || f == nil || n.Outdated || f.Status == statusGone {
			return spot{gone: true}
		}
		_, i := noteContext(f, n.Note)
		return spot{n.Line, i, n.Side, false}
	}
	lines := func() ([]review.Line, int) {
		n, _ := a.reviewNoteAt(st, id)
		if f := st.file(n.Path); f != nil {
			return noteContext(f, n.Note)
		}
		return nil, -1
	}
	ui.Show(func() bool { return room.quote.Get() != quoteNone }, func() {
		type view struct {
			spot
			quote quoteForm
		}
		ui.DynamicOn(func() view { return view{where(), room.quote.Get()} }, func(w view) {
			n, ok := a.reviewNoteAt(st, id)
			if !ok {
				return
			}
			pathLine(n.Path, font.Line, tone.Text2)
			if w.gone {
				oldLine(n.Note, true)
				return
			}
			all, at := lines()
			row(s.Radius(14), s.Background(tone.Well), s.Padding(6, 0, 6, 8)).Children(func() {
				column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					beside, most := 1, 3
					if w.quote == quoteLine {
						beside, most = 0, 1
					}
					for i := max(0, at-beside); i <= min(len(all)-1, at+beside); i++ {
						ink, look := tone.Text3, s.Of(s.SingleLine(true))
						if i == at {
							ink, look = tone.Text, s.Of(s.MaxLines(most))
						}
						ui.Row().Style(s.Gap(8), s.Padding(2, 6), s.Radius(6), s.When(i == at, s.Background(tone.Sel))).Children(func() {
							_, number := lineSide(all[i])
							mono(itoa(number), fontGutter, ink).Style(s.NoShrink(true))
							mono(strings.ReplaceAll(all[i].Text, "\t", "    "), fontCode, ink).Style(look, s.Grow(1), s.Basis(0), s.MinWidth(0))
						})
					}
				})
				move := func(icon, label string, by int) {
					iconButton(icon, label, func() {
						if all, at := lines(); at >= 0 && at+by >= 0 && at+by < len(all) {
							a.moveNote(st, id, all[at+by])
						}
					}).KeepFocus().Disabled(at+by < 0 || at+by >= len(all))
				}
				way := s.Vertical
				if w.quote == quoteLine {
					way = s.Horizontal
				}
				ui.Row().Style(s.NoShrink(true), s.Direction(way)).Children(func() {
					move("chevron-up", "Move the note up", -1)
					move("chevron-down", "Move the note down", 1)
				})
			})
		})
	})
	size := func() int { return len(review.CleanText(d.Get())) }
	save := func() { a.saveNote(st, id) }
	field := ui.TextAreaBase(d).Placeholder("Say what to change").Autocorrect(true).Lines(1, 8).OnChange(a.keepDrafts)
	field.Label("Note").Style(s.MinHeight(func() s.Length { return s.Px(min(84, room.text.Get())) }), s.MaxHeight(func() s.Length { return s.Px(room.text.Get()) }), s.Radius(18), s.Background(tone.Fill), s.Padding(12, 16), face(font.Body), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
	field.OnKey(func(k ui.KeyEvent) bool {
		if k.Key != ui.KeyEnter || k.Mods != ui.Cmd {
			return false
		}
		save()
		return true
	})
	field.Focus()
	ui.Show(func() bool { return size() > review.TextMax }, func() {
		txt(func() string {
			return "This note is too long. Remove " + count(max(1, size()-review.TextMax), "character") + "."
		}, font.Small, tone.Err)
	})
	foot := row(s.Gap(10), s.NoShrink(true), s.Justify(s.End), s.Wrap(func() bool { return a.scale() > 1.1 }))
	tall := foot.Size()
	ui.Watch(func() float32 { return tall.Get().Height }, func(h, _ float32) { buttons.Set(h) })
	foot.Children(func() {
		changed := func() bool {
			a.on()
			n, _ := a.reviewNoteAt(st, id)
			words := strings.TrimSpace(d.Get())
			return words != "" && words != n.Text
		}
		single := func() bool {
			a.on()
			have := a.notes[reviewKey(st.r)]
			return len(have.Notes) == 1 && have.Notes[0].ID == id && have.Notes[0].Editing && have.Sending == "" && a.width() >= 360
		}
		compact := s.When(single, s.PaddingX(10))
		empty := func() bool { n := size(); return n == 0 || n > review.TextMax }
		button(func() string {
			if changed() {
				return "Discard"
			}
			return "Cancel"
		}, lookQuiet, func() {
			n, _ := a.reviewNoteAt(st, id)
			if ui.Untrack(changed) {
				a.askDiscard(st, n)
				return
			}
			st.writes.Set(false)
		}).Style(compact)
		button("Save note", lookMain, save).Style(compact).KeepFocus().Disabled(empty)
		ui.Show(single, func() {
			send := func() {
				if ui.Untrack(single) && a.saveNote(st, id) {
					a.sendNotes(st)
				}
			}
			ui.Show(func() bool { return a.scale() > 1.1 || a.width() < 380 }, func() {
				iconButton("arrow-up", "Send note", send).Style(s.Background(tone.Fill)).KeepFocus().Disabled(empty)
			}, func() {
				button("Send note", lookPlain, send).Style(s.PaddingX(10)).KeepFocus().Disabled(empty)
			})
		})
	})
}
