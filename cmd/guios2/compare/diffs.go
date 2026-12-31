package compare

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func (v *View) allChangedPaths(res *result, diffs map[string]*review.Diff) []string {
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}
	for _, r := range res.Rows {
		if d := diffs[r.Session]; d != nil {
			for _, f := range d.Files {
				add(f.Path)
			}
		}
		for _, f := range r.FileList {
			add(f.Path)
		}
	}
	slices.Sort(paths)
	return paths
}

func testBadge(r attempt) (string, func() s.Color, string) {
	if vf := r.Verify; vf != nil && vf.State != "" {
		switch strings.ToLower(vf.State) {
		case "pass", "passed":
			return "Tests passed", theme.Ok, vf.Command
		case "fail", "failed":
			return "Tests failed", theme.Err, vf.Command
		case "running":
			return "Tests running", theme.Accent, vf.Command
		default:
			return "Tests: " + vf.State, theme.Text3, vf.Command
		}
	}
	if r.LastCommand != nil && strings.Contains(strings.ToLower(r.LastCommand.Cmdline), "test") {
		if r.LastCommand.Exit == 0 {
			return "Tests passed", theme.Ok, r.LastCommand.Cmdline
		}
		return "Tests failed", theme.Err, r.LastCommand.Cmdline
	}
	return "No test run", theme.Text4, ""
}

func (v *View) attemptHeaderStrip(res *result, diffs map[string]*review.Diff) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Stretch), s.Width(s.Fill), s.NoShrink(true), s.Overflow(s.ScrollX)).Children(func() {
		for idx, row := range res.Rows {
			r := row
			i := idx
			v.attemptHeaderCard(res, r, i)
		}
	})
	paths := v.allChangedPaths(res, diffs)
	if len(paths) > 1 {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill), s.NoShrink(true), s.Overflow(s.ScrollX)).Children(func() {
			allActive := func() bool { return v.selectedFile.Get() == "" }
			ui.ButtonBase().Style(s.Height(26), s.Padding(0, 10), s.Radius(7), s.BorderWidth(1), s.BorderColor(theme.Line),
				s.Background(func() s.Color {
					if allActive() {
						return theme.NavActive()
					}
					return theme.Fill()
				}),
				s.TextColor(func() s.Color {
					if allActive() {
						return theme.AccentText()
					}
					return theme.Text2()
				}),
				s.FontSize(12), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true)).
				Label("All files").OnClick(func() { v.selectedFile.Set("") }).
				Children(func() { ui.Text("All files (" + strconv.Itoa(len(paths)) + ")") })
			for _, fp := range paths {
				filePath := fp
				active := func() bool { return v.selectedFile.Get() == filePath }
				ui.ButtonBase().Style(s.Height(26), s.Padding(0, 10), s.Radius(7), s.BorderWidth(1), s.BorderColor(theme.Line),
					s.Background(func() s.Color {
						if active() {
							return theme.NavActive()
						}
						return theme.Fill()
					}),
					s.TextColor(func() s.Color {
						if active() {
							return theme.AccentText()
						}
						return theme.Text2()
					}),
					s.FontSize(12), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true)).
					Label("Filter file " + filePath).OnClick(func() { v.selectedFile.Set(filePath) }).
					Children(func() { ui.Text(filePath) })
			}
		})
	}
}

func (v *View) attemptHeaderCard(res *result, r attempt, i int) {
	on := func() bool { return v.focus.Get() == i }
	picked := res.Verdict != nil && res.Verdict.Pick == r.Session
	col := ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(324), s.Gap(6), s.Padding(12, 14), s.Radius(10),
		s.Background(theme.Pane), s.Cursor(s.CursorPointer),
		s.BorderWidth(func() float32 {
			if on() {
				return 2
			}
			return 1
		}),
		s.BorderColor(func() s.Color {
			if on() {
				return theme.Accent()
			}
			return theme.Line()
		}))
	col.Label("Attempt " + letter(i) + ", " + r.Branch).KeepFocus().OnClick(func() {
		if v.focus.Peek() != i {
			v.armed.Set("")
		}
		v.focus.Set(i)
	}).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Clicks == 2 {
			v.goTo()
		}
	}).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Box().Style(s.Width(22), s.Height(22), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color {
					if on() {
						return theme.Accent()
					}
					return theme.Accent().Alpha(0.18)
				})).Children(func() {
				ui.Text(letter(i)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
					if on() {
						return theme.AccentInk()
					}
					return theme.Accent()
				}))
			})
			ui.Text(r.Branch).Tooltip(r.Branch).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
			if picked {
				chip("Judge's pick", theme.Accent)
			}
			word, stCol := stateOf(r)
			chip(word, stCol)
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			agent := cmp.Or(r.Agent, r.Harness, "Agent")
			ui.Text(agent).Tooltip(agent).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.MinWidth(0), s.Ellipsis("…"))
			if r.Files != nil {
				files := strconv.Itoa(*r.Files) + " files"
				if *r.Files == 1 {
					files = "1 file"
				}
				ui.Text(files).Style(s.NoShrink(true), s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true))
			}
			if r.Added != nil && *r.Added > 0 {
				ui.Text(plus(*r.Added)).Style(s.NoShrink(true), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Ok), s.SingleLine(true))
			}
			if r.Removed != nil && *r.Removed > 0 {
				ui.Text(minus(*r.Removed)).Style(s.NoShrink(true), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Err), s.SingleLine(true))
			}
			ui.Box().Style(s.Grow(1))
			tLabel, tCol, tTip := testBadge(r)
			if tTip != "" {
				ui.Box().Tooltip(tTip).Children(func() { chip(tLabel, tCol) })
			} else {
				chip(tLabel, tCol)
			}
		})
		lastWords := flat(cmp.Or(r.LastWords, r.Note))
		if lastWords == "" && r.LastCommand != nil && r.LastCommand.Cmdline != "" {
			lastWords = "Last command: " + flat(r.LastCommand.Cmdline)
		}
		if lastWords != "" {
			ui.Box().Style(s.Padding(6, 9), s.Radius(7), s.Background(theme.Well), s.Width(s.Fill)).Children(func() {
				ui.Text(lastWords).Style(s.FontSize(12), s.LineHeight(1.35), s.TextColor(theme.Text2), s.MaxLines(2), s.Ellipsis("…"))
			})
		} else if len(r.FileList) == 0 && (r.Files == nil || *r.Files == 0) {
			ui.Text("No changes yet.").Style(s.FontSize(12), s.TextColor(theme.Text4))
		}
	})
}

func (v *View) syncedDiffs(res *result, diffs map[string]*review.Diff) {
	paths := v.allChangedPaths(res, diffs)
	filter := v.selectedFile.Get()
	var shown []string
	for _, p := range paths {
		if filter == "" || p == filter {
			shown = append(shown, p)
		}
	}
	if len(shown) == 0 {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Radius(10), s.BorderWidth(1), s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
			ui.Text("No file changes yet").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
			ui.Text("File diffs appear side by side once an attempt edits a file.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
		})
		return
	}
	mono := theme.CodeFont(v.o.MonoFont)
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			for _, fp := range shown {
				v.syncedFileBlock(res, diffs, fp, mono)
			}
		})
	})
}

func (v *View) syncedFileBlock(res *result, diffs map[string]*review.Diff, filePath, mono string) {
	ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.Background(theme.Pane), s.BorderColor(theme.Line), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Height(38), s.Padding(0, 14), s.Gap(10), s.Align(s.Center),
			s.Background(theme.PaneHdr), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
			ui.Text(filePath).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
			for i, r := range res.Rows {
				add, rem, changed := fileStatsForAttempt(r, diffs[r.Session], filePath)
				if !changed {
					continue
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Text(letter(i)+":").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text3))
					if add > 0 {
						ui.Text(plus(add)).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Ok))
					}
					if rem > 0 {
						ui.Text(minus(rem)).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Err))
					}
				})
			}
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
			for i, r := range res.Rows {
				if i > 0 {
					ui.Box().Style(s.Width(1), s.Background(theme.Line), s.NoShrink(true))
				}
				v.attemptFileColumn(r, i, diffs[r.Session], filePath, mono)
			}
		})
	})
}

func fileStatsForAttempt(r attempt, d *review.Diff, filePath string) (add, rem int, changed bool) {
	if d != nil {
		if f := d.FileByPath(filePath); f != nil {
			return f.Added, f.Removed, true
		}
	}
	for _, fs := range r.FileList {
		if fs.Path == filePath {
			return fs.Added, fs.Removed, true
		}
	}
	return 0, 0, false
}

func (v *View) attemptFileColumn(r attempt, i int, d *review.Diff, filePath, mono string) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
		var f *review.File
		if d != nil {
			f = d.FileByPath(filePath)
		}
		if f == nil {
			add, rem, hasStat := fileStatsForAttempt(r, nil, filePath)
			ui.Column().Style(s.Padding(12, 14), s.Gap(4)).Children(func() {
				if hasStat {
					ui.Text(fmtFileStat(letter(i), add, rem)).Style(s.FontSize(12), s.TextColor(theme.Text2))
				} else {
					ui.Text("Unchanged in "+letter(i)).Style(s.FontSize(12), s.TextColor(theme.Text4))
				}
			})
			return
		}
		for _, h := range f.Hunks {
			ui.Row().Style(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 12), s.Align(s.Center),
				s.Background(theme.Well), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
				ui.Text(h.Header).Style(s.Font(mono), s.FontSize(11.5), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"))
			})
			lines := make([]string, len(h.Lines))
			for li, ln := range h.Lines {
				lines[li] = ln.Text
			}
			hl := diffview.Highlight(filePath, lines)
			for li, ln := range h.Lines {
				var sp []diffview.Span
				if li < len(hl) {
					sp = hl[li]
				}
				bg := func() s.Color { return s.Transparent }
				opChar, opCol := " ", theme.Text3
				switch ln.Op {
				case review.OpAdd:
					bg = theme.OkSoft
					opChar, opCol = "+", theme.Ok
				case review.OpDelete:
					bg = theme.ErrSoft
					opChar, opCol = "-", theme.Err
				}
				numStr := ""
				if ln.New > 0 {
					numStr = strconv.Itoa(ln.New)
				} else if ln.Old > 0 {
					numStr = strconv.Itoa(ln.Old)
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Height(24), s.Padding(0, 10), s.Gap(6), s.Align(s.Center), s.Background(bg), s.Width(s.Fill)).Children(func() {
					ui.Text(numStr).Style(s.Width(28), s.TextAlign(s.End), s.Font(mono), s.FontSize(11.5), s.TextColor(theme.Text3), s.NoShrink(true))
					ui.Text(opChar).Style(s.Width(12), s.TextAlign(s.Center), s.Font(mono), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(opCol), s.NoShrink(true))
					ui.Spans(theme.CodeSpans(ln.Text, sp)).Style(s.Font(mono), s.FontSize(12), s.FontFeatures("calt=0,liga=0,dlig=0,clig=0"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				})
			}
		}
	})
}

func fmtFileStat(lbl string, add, rem int) string {
	return "Changed in " + lbl + " (+" + strconv.Itoa(add) + " -" + strconv.Itoa(rem) + ")"
}
