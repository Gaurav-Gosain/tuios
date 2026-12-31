package files

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
	"github.com/Gaurav-Gosain/tuios/internal/linediff"
)

// ErrFileChanged reports that the file on disk changed since it was read.
var ErrFileChanged = errors.New("file changed on disk")

type discardAction struct {
	kind string
	arg  string
}

// IsDirty reports whether the inline editor has unsaved changes.
func (sc *Screen) IsDirty() bool {
	return sc.Editing.Peek() && sc.EditText.Peek() != sc.editOrig.Peek()
}

// Dirty reactively reports whether the inline editor has unsaved changes.
func (sc *Screen) Dirty() bool {
	return sc.Editing.Get() && sc.EditText.Get() != sc.editOrig.Get()
}

// CanUndo reports whether at least one previous text snapshot can be restored.
func (sc *Screen) CanUndo() bool {
	_ = sc.undoRev.Get()
	return len(sc.undoStack) > 0
}

func (sc *Screen) tabWidth() int {
	if sc.opts.TabWidth != nil {
		if w := sc.opts.TabWidth(); w > 0 {
			return w
		}
	}
	return theme.TabWidth
}

// StartEdit enters inline editing mode for the currently open text file.
func (sc *Screen) StartEdit() {
	pd := sc.preview.Peek()
	if pd.path == "" || pd.kind == preview.Image || pd.kind == preview.Binary {
		return
	}
	sc.editOrig.Set(pd.text)
	sc.editBaseHash = pd.hash
	sc.undoStack = nil
	sc.undoLast = pd.text
	sc.undoRev.Set(sc.undoRev.Peek() + 1)
	sc.discardPending.Set(discardAction{})
	sc.conflictDisk.Set("")
	sc.conflictShowBoth.Set(false)
	sc.EditText.Set(pd.text)
	sc.Editing.Set(true)
	sc.Status.Set("")
	sc.StatusErr.Set(false)
}

// SetEditText replaces the editor text and records the prior text for Undo.
func (sc *Screen) SetEditText(next string) {
	cur := sc.EditText.Peek()
	if cur == next {
		return
	}
	sc.pushUndo(cur)
	sc.undoLast = next
	sc.EditText.Set(next)
}

func (sc *Screen) recordUndoOnChange() {
	cur := sc.EditText.Peek()
	if cur == sc.undoLast {
		return
	}
	sc.pushUndo(sc.undoLast)
	sc.undoLast = cur
}

func (sc *Screen) pushUndo(prev string) {
	if len(sc.undoStack) > 0 && sc.undoStack[len(sc.undoStack)-1] == prev {
		return
	}
	sc.undoStack = append(sc.undoStack, prev)
	if len(sc.undoStack) > 64 {
		sc.undoStack = sc.undoStack[len(sc.undoStack)-64:]
	}
	sc.undoRev.Set(sc.undoRev.Peek() + 1)
}

// Undo restores the previous text snapshot in the inline editor.
func (sc *Screen) Undo() {
	if len(sc.undoStack) == 0 {
		return
	}
	prev := sc.undoStack[len(sc.undoStack)-1]
	sc.undoStack = sc.undoStack[:len(sc.undoStack)-1]
	sc.undoLast = prev
	sc.undoRev.Set(sc.undoRev.Peek() + 1)
	sc.EditText.Set(prev)
}

// RequestCancel closes the editor, asking first when unsaved changes exist.
func (sc *Screen) RequestCancel() {
	if sc.IsDirty() {
		sc.discardPending.Set(discardAction{kind: "cancel"})
		return
	}
	sc.clearEditorState()
}

// RequestBack leaves Files, asking first when unsaved changes exist.
func (sc *Screen) RequestBack() {
	if sc.IsDirty() {
		sc.discardPending.Set(discardAction{kind: "back"})
		return
	}
	sc.leaveFiles()
}

func (sc *Screen) leaveFiles() {
	sc.clearEditorState()
	sc.Open.Set(false)
	if sc.opts.OnBack != nil {
		sc.opts.OnBack()
	}
}

func (sc *Screen) clearEditorState() {
	sc.Editing.Set(false)
	sc.EditText.Set("")
	sc.editOrig.Set("")
	sc.undoStack = nil
	sc.undoLast = ""
	sc.undoRev.Set(sc.undoRev.Peek() + 1)
	sc.discardPending.Set(discardAction{})
	sc.conflictDisk.Set("")
	sc.conflictShowBoth.Set(false)
}

// ConfirmDiscard applies the pending navigation or cancel action after confirmation.
func (sc *Screen) ConfirmDiscard() {
	act := sc.discardPending.Peek()
	sc.clearEditorState()
	switch act.kind {
	case "back":
		sc.leaveFiles()
	case "open":
		sc.openFileNow(act.arg)
	case "machine":
		sc.selectMachineNow(act.arg)
	}
}

// KeepEditing dismisses the discard confirmation prompt.
func (sc *Screen) KeepEditing() {
	sc.discardPending.Set(discardAction{})
}

// TakeDiskVersion replaces the editor buffer with the newer version on disk.
func (sc *Screen) TakeDiskVersion() {
	disk := sc.conflictDisk.Peek()
	if disk == "" && !sc.Editing.Peek() {
		return
	}
	sc.pushUndo(sc.EditText.Peek())
	sc.undoLast = disk
	sc.EditText.Set(disk)
	sc.editOrig.Set(disk)
	sc.editBaseHash = git.Hash([]byte(disk))
	sc.conflictDisk.Set("")
	sc.conflictShowBoth.Set(false)
	sc.StatusErr.Set(false)
	sc.Status.Set("Loaded the newer version from disk.")
}

// KeepMine saves the edited buffer even when the file on disk changed.
func (sc *Screen) KeepMine() {
	sc.saveEditedFile(true)
}

// ToggleShowBoth toggles the side-by-side comparison during a save conflict.
func (sc *Screen) ToggleShowBoth() {
	sc.conflictShowBoth.Set(!sc.conflictShowBoth.Peek())
}

func (sc *Screen) saveEditedFile(force bool) {
	pd := sc.preview.Peek()
	if pd.path == "" || sc.opts.OnSaveFile == nil {
		return
	}
	content := sc.EditText.Peek()
	baseHash := sc.editBaseHash
	fn := sc.opts.OnSaveFile
	c := sc.ctx
	finish := func(newHash, diskText string, err error) {
		if errors.Is(err, ErrFileChanged) {
			sc.conflictDisk.Set(diskText)
			sc.StatusErr.Set(false)
			sc.Status.Set("")
			return
		}
		if err != nil {
			sc.StatusErr.Set(true)
			msg := "Could not save " + pd.name + ": " + err.Error()
			sc.Status.Set(msg)
			if sc.opts.Notify != nil {
				sc.opts.Notify(msg)
			}
			return
		}
		sc.conflictDisk.Set("")
		sc.conflictShowBoth.Set(false)
		sc.discardPending.Set(discardAction{})
		next := decodePreview(pd.host, pd.path, pd.name, []byte(content), nil)
		if newHash != "" {
			next.hash = newHash
		}
		sc.editBaseHash = next.hash
		sc.editOrig.Set(content)
		sc.Editing.Set(false)
		sc.preview.Set(next)
		sc.StatusErr.Set(false)
		msg := "Saved " + pd.name + "."
		sc.Status.Set(msg)
		if sc.opts.Notify != nil {
			sc.opts.Notify(msg)
		}
	}
	if c == nil {
		newHash, diskText, err := fn(pd.host, pd.path, baseHash, content, force)
		finish(newHash, diskText, err)
		return
	}
	go func() {
		newHash, diskText, err := fn(pd.host, pd.path, baseHash, content, force)
		c.Post(func() { finish(newHash, diskText, err) })
	}()
}

func syntaxTextRanges(name, text string) []ui.TextRange {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > 2500 {
		return nil
	}
	allSpans := diffview.Highlight(name, lines)
	var ranges []ui.TextRange
	runeBase := 0
	for i, line := range lines {
		if i < len(allSpans) {
			for _, sp := range allSpans[i] {
				if sp.Class == diffview.Plain || sp.Start < 0 || sp.End > len(line) || sp.Start >= sp.End {
					continue
				}
				rs := runeBase + utf8.RuneCountInString(line[:sp.Start])
				re := rs + utf8.RuneCountInString(line[sp.Start:sp.End])
				ranges = append(ranges, ui.TextRange{
					Start: rs,
					End:   re,
					Color: theme.SyntaxColor(sp.Class),
				})
			}
		}
		runeBase += utf8.RuneCountInString(line) + 1
	}
	return ranges
}

func (sc *Screen) editorBody(pd previewData) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(12, 16), s.Gap(10)).Children(func() {
		ui.Show(func() bool { return sc.discardPending.Get().kind != "" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Padding(10, 14), s.Gap(10), s.Radius(9), s.Align(s.Center),
				s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2), s.NoShrink(true)).Children(func() {
				ui.Text("You have unsaved changes in "+pd.name+".").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.Grow(1))
				ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
					Label("Keep editing").OnClick(sc.KeepEditing).
					Children(func() { ui.Text("Keep editing") })
				ui.ButtonBase().Style(scActBtn, s.Background(theme.ErrSoft), s.BorderColor(theme.Err), s.TextColor(theme.Err)).
					Label("Discard changes").OnClick(sc.ConfirmDiscard).
					Children(func() { ui.Text("Discard changes") })
			})
		})

		ui.Show(func() bool { return sc.conflictDisk.Get() != "" }, func() {
			ui.Column().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Padding(10, 14), s.Gap(8), s.Radius(9), s.Align(s.Center),
					s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2)).Children(func() {
					ui.Text(pd.name+" changed on disk since you opened it.").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.Grow(1))
					ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
						Label("Show both").OnClick(sc.ToggleShowBoth).
						Children(func() { ui.Text("Show both") })
					ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
						Label("Take theirs").OnClick(sc.TakeDiskVersion).
						Children(func() { ui.Text("Take theirs") })
					ui.ButtonBase().Style(scActBtn, s.Background(theme.Accent), s.BorderColor(s.Transparent), s.TextColor(theme.AccentInk)).
						Label("Keep mine").OnClick(sc.KeepMine).
						Children(func() { ui.Text("Keep mine") })
				})
				ui.Show(sc.conflictShowBoth.Get, func() {
					sc.conflictBothPane(pd.name)
				})
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.MinHeight(0),
			s.Radius(10), s.BorderWidth(1), s.BorderColor(theme.Line), s.Background(theme.Well), s.Overflow(s.Clip)).Children(func() {
			ranges := ui.NewMemoFunc(func() []ui.TextRange {
				return syntaxTextRanges(pd.name, sc.EditText.Get())
			}, func(a, b []ui.TextRange) bool { return false })
			linesRef := ui.NewSignal[ui.Reader[ui.TextLines]](nil)
			ui.Box().Style(s.Width(48), s.Height(s.Fill), s.Background(theme.PaneHdr),
				s.BorderWidth(0, 1, 0, 0), s.BorderColor(theme.Line), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					var tl ui.TextLines
					if r := linesRef.Get(); r != nil {
						tl = r.Get()
					}
					n := tl.Count()
					if n <= 0 {
						n = strings.Count(sc.EditText.Get(), "\n") + 1
					}
					maxShow := min(n, 400)
					for i := range maxShow {
						top := tl.Origin.Y + tl.Top(i) - tl.ScrollY
						if tl.Count() == 0 {
							top = 12 + float32(i)*19.5
						}
						if top < -24 || top > 1200 {
							continue
						}
						ui.Text(strconv.Itoa(i + 1)).Style(
							s.Position(s.Absolute), s.Left(0), s.Right(8), s.Top(top),
							s.Font(sc.opts.MonoFont), s.FontSize(12), s.TextAlign(s.End),
							s.FontFeatures("tnum"), s.TextColor(theme.Text4),
						)
					}
				})
			})
			ta := ui.TextAreaBase(sc.EditText)
			linesRef.Set(ta.TrackLines())
			ta.TextRanges(ranges).
				OnChange(sc.recordUndoOnChange).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods == 0 && k.Key == ui.KeyTab {
						start, end := ta.TextSelection()
						sc.pushUndo(sc.EditText.Peek())
						ta.ReplaceText(start, end, "\t")
						ta.SetTextSelection(start+1, start+1)
						sc.undoLast = sc.EditText.Peek()
						return true
					}
					cmd := k.Mods&(ui.Ctrl|ui.Super) != 0
					if cmd && k.Key == ui.KeyZ {
						sc.Undo()
						return true
					}
					if cmd && k.Key == ui.KeyS {
						sc.saveEditedFile(false)
						return true
					}
					return false
				}).
				Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(12),
					s.Background(s.Transparent), s.Font(sc.opts.MonoFont), s.FontSize(13),
					s.LineHeight(1.5), s.TabSize(func() float32 { return float32(sc.tabWidth()) }),
					s.FontFeatures("calt=0,liga=0,dlig=0,clig=0"),
					s.TextColor(theme.Text)).
				Label("Inline file editor").AutoFocus().FocusRing(false)
		})
	})
}

type conflictPair struct {
	sep      string
	mineNum  int
	mineText string
	mineKind byte
	diskNum  int
	diskText string
	diskKind byte
}

func buildConflictPairs(mineText, diskText string, showAll bool) ([]conflictPair, int) {
	mineLines := linediff.Split(mineText)
	diskLines := linediff.Split(diskText)
	ops := linediff.Diff(diskLines, mineLines)
	diffCount := 0
	for _, op := range ops {
		if op.Op != ' ' {
			diffCount++
		}
	}
	pairRun := func(hOps []linediff.Op, diskStart, mineStart int) []conflictPair {
		var rows []conflictPair
		dn, mn := diskStart, mineStart
		for i := 0; i < len(hOps); {
			if hOps[i].Op == ' ' {
				rows = append(rows, conflictPair{
					mineNum: mn, mineText: hOps[i].Line, mineKind: ' ',
					diskNum: dn, diskText: hOps[i].Line, diskKind: ' ',
				})
				dn++
				mn++
				i++
				continue
			}
			var removed, added []string
			for i < len(hOps) && hOps[i].Op == '-' {
				removed = append(removed, hOps[i].Line)
				i++
			}
			for i < len(hOps) && hOps[i].Op == '+' {
				added = append(added, hOps[i].Line)
				i++
			}
			n := max(len(removed), len(added))
			for k := range n {
				var p conflictPair
				if k < len(added) {
					p.mineNum = mn
					p.mineText = added[k]
					p.mineKind = '+'
					mn++
				}
				if k < len(removed) {
					p.diskNum = dn
					p.diskText = removed[k]
					p.diskKind = '-'
					dn++
				}
				rows = append(rows, p)
			}
		}
		return rows
	}
	if showAll {
		return pairRun(ops, 1, 1), diffCount
	}
	hunks := linediff.Hunks(ops, 1)
	if len(hunks) == 0 {
		return pairRun(ops, 1, 1), 0
	}
	var out []conflictPair
	prevDiskEnd := 0
	for idx, h := range hunks {
		if idx > 0 {
			skipped := h.AStart - prevDiskEnd - 1
			if skipped > 0 {
				out = append(out, conflictPair{sep: strconv.Itoa(skipped) + " unchanged lines"})
			}
		} else if h.AStart > 1 {
			out = append(out, conflictPair{sep: strconv.Itoa(h.AStart-1) + " unchanged lines above"})
		}
		out = append(out, pairRun(h.Ops, h.AStart, h.BStart)...)
		prevDiskEnd = h.AStart + max(h.ACount-1, 0)
	}
	if rem := len(diskLines) - prevDiskEnd; rem > 0 {
		out = append(out, conflictPair{sep: strconv.Itoa(rem) + " unchanged lines below"})
	}
	return out, diffCount
}

func (sc *Screen) conflictBothPane(name string) {
	ui.Column().Style(s.Height(250), s.Width(s.Fill), s.Radius(9), s.Background(theme.Well),
		s.BorderWidth(1), s.BorderColor(theme.Line), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
		ui.Dynamic(func() {
			mine := sc.EditText.Get()
			disk := sc.conflictDisk.Get()
			showAll := sc.conflictAllLines.Get()
			pairs, diffCount := buildConflictPairs(mine, disk, showAll)
			mineAll := linediff.Split(mine)
			diskAll := linediff.Split(disk)
			mineSpans := diffview.Highlight(name, mineAll)
			diskSpans := diffview.Highlight(name, diskAll)
			tabW := sc.tabWidth()
			summary := strconv.Itoa(diffCount) + " changed lines"
			if diffCount == 1 {
				summary = "1 changed line"
			}
			toggleLbl := "Show all lines"
			if showAll {
				toggleLbl = "Changes only"
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Padding(6, 10), s.Gap(8), s.Align(s.Center),
				s.Background(theme.PaneHdr), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line), s.NoShrink(true)).Children(func() {
				ui.Text("Your version").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.Basis(0))
				ui.Text("On disk").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.Basis(0))
				ui.Text(summary).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(theme.Text3), s.NoShrink(true))
				ui.ButtonBase().Style(s.Height(22), s.Padding(0, 8), s.Radius(5), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line),
					s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.Cursor(s.CursorPointer), s.NoShrink(true)).
					Label(toggleLbl).OnClick(func() { sc.conflictAllLines.Set(!sc.conflictAllLines.Peek()) }).
					Children(func() { ui.Text(toggleLbl) })
			})
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Padding(6, 0), s.Gap(1), s.Width(s.Fill)).Children(func() {
					renderSide := func(num int, text string, kind byte, allSpans [][]diffview.Span) {
						bg := func() s.Color {
							switch kind {
							case '+':
								return theme.OkSoft()
							case '-':
								return theme.ErrSoft()
							default:
								return s.Transparent
							}
						}
						var sp []diffview.Span
						if num > 0 && num-1 < len(allSpans) {
							sp = allSpans[num-1]
						}
						numStr := ""
						if num > 0 {
							numStr = strconv.Itoa(num)
						}
						ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Basis(0), s.MinWidth(0),
							s.Padding(1, 10), s.Gap(8), s.Align(s.Center), s.Background(bg)).Children(func() {
							ui.Text(numStr).Style(s.Width(28), s.Font(sc.opts.MonoFont), s.FontSize(11),
								s.FontFeatures("tnum"), s.TextAlign(s.End), s.TextColor(theme.Text4), s.NoShrink(true))
							if num > 0 {
								ui.Spans(func() []ui.Span { return theme.CodeSpansTabs(text, sp, tabW) }).
									Style(s.Font(sc.opts.MonoFont), s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							} else {
								ui.Box().Style(s.Grow(1), s.Height(16))
							}
						})
					}
					for _, pr := range pairs {
						if pr.sep != "" {
							ui.Row().Style(s.Direction(s.Horizontal), s.Padding(3, 12), s.Justify(s.Center),
								s.Background(theme.Pane), s.BorderWidth(1, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
								ui.Text("··· "+pr.sep+" ···").Style(s.FontSize(11), s.TextColor(theme.Text4))
							})
							continue
						}
						p := pr
						ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
							renderSide(p.mineNum, p.mineText, p.mineKind, mineSpans)
							ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(theme.Line), s.NoShrink(true))
							renderSide(p.diskNum, p.diskText, p.diskKind, diskSpans)
						})
					}
				})
			})
		})
	})
}
