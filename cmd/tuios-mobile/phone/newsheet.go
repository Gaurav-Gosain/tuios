package phone

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/mobile"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// workFont is the type of the text for new work.
var workFont = appui.Font{Size: 20, Line: 28, Weight: 400}

const (
	boxRadius  = 26
	chipRadius = 15
)

// newSheet is the sheet of New. Without a keyboard it shows the choices below
// the text and Start at the bottom. Over the keyboard it shows the text and one
// line with the choices and Start.
func (a *App) newSheet() {
	a.offersWhile(a.newOpen.Get)
	size, safe, tight, typing := ui.Current().Size(), ui.Current().SafeArea(), tightOver(), keyboardOver()
	ui.DialogBase(a.newOpen, func(back, panel ui.Element) {
		height := ui.NewSignal(float32(0))
		radius := float32(28)
		if mobile.Current() == mobile.Cupertino {
			radius = 14
		}
		back.Style(s.Dynamic(func() s.Attr {
			if a.inMiddle() {
				return s.Padding(dialogInset)
			}
			return s.Justify(s.End)
		}))
		wide := func() float32 { return a.dialogWidth(tight(), size.Get(), safe.Get()) }
		dialog := s.Of(s.MinWidth(280), s.Width(wide), s.MaxWidth(wide), s.PaddingX(4), s.PaddingTop(func() float32 {
			if tight() {
				return 0
			}
			return 12
		}), s.Radius(28), s.Background(tone.Sheet), s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: s.RGBA(0, 0, 0, 0.25)}), overKeyboard(0.86))
		motion := a.comesFrom(ui.Untrack(size.Get))
		if !ui.Untrack(a.inMiddle) {
			y := ui.Untrack(size.Get).Height
			motion = s.Of(ui.Animate(&ui.Transition{Animation: sheetSpring, Pose: true}), s.Enter(s.Y(y)), s.Exit(s.Y(y)))
		}
		detent := func() float32 {
			h, in := size.Get().Height, safe.Get()
			const full = 0.92
			if h <= 0 {
				return full
			}
			if typing() {
				return max(full, (h-in.Top-8)/h)
			}
			if !a.form.choosing() && height.Get() > 0 {
				return min(full, (height.Get()+grabber+in.Bottom)/h)
			}
			return full
		}
		panel.Label("New agent").Style(columnStyle, motion, s.Dynamic(func() s.Attr {
			if a.inMiddle() {
				if a.newBeside() {
					return s.Of(dialog, s.Direction(s.Horizontal), s.Align(s.Center))
				}
				return dialog
			}
			return s.Of(s.Width(s.Fill), s.Height(s.Percent(detent()*100)), s.PaddingBottom(safe.Get().Bottom), s.Background(tone.Sheet), s.Radius(radius), s.Shadow(s.BoxShadow{Y: -2, Blur: 16, Color: s.RGBA(0, 0, 0, 0.18)}))
		}))
		a.newPull(back, panel, detent)
		ui.Show(func() bool { return !a.inMiddle() }, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(s.Percent(50)), s.Height(s.Percent(150)), s.Background(tone.Sheet)).IgnoreInput(true)
			ui.Box().Style(s.Width(36), s.Height(5), s.Radius(2.5), s.Background(s.Palette.TextMuted.Alpha(0.35)), s.AlignSelf(s.Center), s.NoShrink(true), s.Top(8))
			ui.Box().Style(s.Height(12), s.NoShrink(true))
		})
		a.newBody(s.Dynamic(func() s.Attr {
			if a.inMiddle() {
				if a.newBeside() {
					return s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(a.newRoom()()))
				}
				return s.Shrink(1)
			}
			return s.Of(s.Grow(1), s.Basis(0))
		}), height)
	})
}

// choosing reports whether a choice shows in place of the text.
func (f *newForm) choosing() bool { return f.agents.Get() || f.places.Get() || f.more.Get() }

// shut goes back from a choice to the text.
func (f *newForm) shut() {
	f.agents.Set(false)
	f.places.Set(false)
	f.more.Set(false)
}

// choose shows one choice in place of the text, or the text again.
func (f *newForm) choose(open *ui.Signal[bool]) {
	on := !open.Peek()
	f.shut()
	open.Set(on)
}

func (a *App) newBody(grow s.Attr, height *ui.Signal[float32]) {
	f, v, typing := a.form, a.newViewMemo(), keyboardOver()
	ui.Watch(f.text.Get, func(_, _ string) { a.keepForm() })
	a.holdPlace()
	low := ui.NewSignal(float32(0))
	work, head, room := textSize(workFont), textSize(font.Sheet), a.newRoom()
	tight := tightOver()
	least := func() float32 {
		if tight() {
			return 2*work()*workFont.Line/workFont.Size + 20
		}
		return 2*work()*workFont.Line/workFont.Size + 28
	}
	button := textSize(font.Button)
	cramped := func() bool { return typing() && room()-max(52, button()*1.3+24)-24 < least() }
	headRoom := func() float32 { return max(48, head()*font.Sheet.Line/font.Sheet.Size) }
	hasHead := func() bool {
		need := least()
		if !a.inMiddle() {
			need += work() * workFont.Line / workFont.Size
		}
		return !typing() || !cramped() && room()-low.Get()-headRoom() >= need
	}
	box := func() float32 {
		if a.newBeside() {
			return room()
		}
		h := room() - low.Get()
		if hasHead() {
			h -= headRoom()
		} else if a.inMiddle() && !cramped() {
			h -= 8
		}
		if a.inMiddle() {
			h = min(h, 320)
		}
		if cramped() {
			return max(h, 56)
		}
		return max(h, least())
	}

	top := column(s.NoShrink(true), s.PaddingX(func() float32 {
		if a.newBeside() {
			return 0
		}
		return margin
	}), s.PaddingTop(func() float32 {
		if a.inMiddle() && !hasHead() && !cramped() {
			return 8
		}
		return 0
	})).Children(func() {
		ui.Show(hasHead, func() { a.newHead(v) })
	})
	var in *ui.TextAreaElement
	var under ui.Element
	column(grow, s.MinHeight(0)).Children(func() {
		ui.ScrollView().Style(grow, s.MinHeight(0)).AccessHidden(f.choosing).IgnoreInput(f.places).Children(func() {
			under = column(s.PaddingX(margin)).Children(func() {
				in = a.newText(v, typing, cramped, box)
				ui.Show(func() bool { return !typing() }, func() {
					ui.Show(func() bool { return v.Get().away }, func() { column(s.PaddingBottom(20)).Children(func() { a.nothingAnswers(v) }) }, func() {
						a.newChoices(v)
						ui.Show(func() bool { return a.scale() >= hugeText }, func() { a.terminalInstead(v) })
					})
				})
			})
		})
		ui.Show(f.choosing, func() { a.newChoice(v) })
	})
	visible := ui.NewSignal(f.text.Peek())
	ui.Watch(f.choosing, func(on, _ bool) {
		if on {
			visible.Set(f.text.Peek())
		}
	})
	review := func() bool { return f.card != nil && f.choosing() && f.text.Get() != visible.Get() }
	start := func(brief bool) ui.Element { return a.startButton(v, brief, in, review) }
	foot := column(s.NoShrink(true), s.PaddingX(func() float32 {
		if a.newBeside() {
			return 10
		}
		return margin
	})).KeepFocus().Children(func() {
		ui.Show(typing, func() { a.newLine(v, cramped, hasHead, start) }, func() {
			ui.Show(func() bool { return !f.choosing() }, func() { a.newFoot(v, start) })
		})
	})
	ui.Watch(func() float32 { return foot.Size().Get().Height }, func(h, _ float32) { low.Set(h) })
	ui.Watch(func() float32 { return top.Size().Get().Height + under.Size().Get().Height + foot.Size().Get().Height }, func(h, _ float32) { height.Set(h) })
	ui.Watch(typing, func(now, was bool) {
		if was && !now {
			f.agents.Set(false)
			f.more.Set(false)
		}
	})
	ui.Watch(f.choosing, func(now, was bool) {
		if was && !now && ui.Untrack(typing) {
			in.AutoFocus()
		}
	})
}

// newRoom is the height that the title, the text and the line below it share
// over the keyboard.
func (a *App) newRoom() func() float32 {
	size, safe, tight := ui.Current().Size(), ui.Current().SafeArea(), tightOver()
	return func() float32 {
		h, in := size.Get().Height, safe.Get()
		if a.inMiddle() && tight() {
			return min(h*0.86, h-in.Top-in.Bottom-8)
		}
		if a.inMiddle() {
			return min(h*0.86, h-in.Top-in.Bottom-margin) - 12 - 4
		}
		return h - in.Top - in.Bottom - 8 - 12 - 4
	}
}

// newHead is the title, which leads back from a choice.
func (a *App) newHead(v *ui.Memo[newView]) {
	f := a.form
	row(s.Gap(4), s.MinHeight(48)).Children(func() {
		ui.Show(f.choosing, func() {
			iconButton("chevron-left", "Back to the text", f.shut).KeepFocus().Style(s.MarginLeft(-14))
		})
		txt(func() string {
			switch {
			case f.agents.Get():
				return "Agent on " + v.Get().Machine
			case f.places.Get():
				return "Folder"
			case f.more.Get():
				return "More"
			}
			return "New agent"
		}, font.Sheet, tone.Text).Role(ui.RoleHeading).Style(s.Grow(1), s.Basis(0))
		iconButton("x", "Close", func() { a.newOpen.Set(false) }).Style(s.MarginRight(-13))
	})
}

// newText is the text box of New. tall is its height over the keyboard. It is
// as high as its whole lines, so no line shows cut. While it is cramped the text
// is smaller, so that two lines show.
func (a *App) newText(v *ui.Memo[newView], typing, cramped func() bool, tall func() float32) (in *ui.TextAreaElement) {
	const label = "What do you need done?"
	f, work, small, tight := a.form, textSize(workFont), textSize(font.Body), tightOver()
	line := func() float32 {
		if cramped() {
			return small() * font.Body.Line / font.Body.Size
		}
		return work() * workFont.Line / workFont.Size
	}
	over := func() (top, bottom float32) {
		switch {
		case cramped():
			return 4, 4
		case typing() && tight():
			return 12, 8
		}
		return 16, 12
	}
	column(s.Background(tone.Well), s.Radius(boxRadius), s.NoShrink(true), s.Dynamic(func() s.Attr {
		if typing() {
			return s.Height(tall())
		}
		return s.Of(s.Height(s.Auto), s.MarginTop(4))
	})).Children(func() {
		hold := column(s.Dynamic(func() s.Attr {
			top, bottom := over()
			pad := s.Of(s.PaddingTop(top), s.PaddingBottom(bottom))
			if typing() {
				return s.Of(pad, s.Grow(1), s.Basis(0), s.MinHeight(0))
			}
			return pad
		}))
		whole := func() float32 {
			top, bottom := over()
			n := float32(int((hold.Size().Get().Height - top - bottom + 1) / line()))
			return max(n, 1)*line() + 0.5
		}
		hold.Children(func() {
			in = ui.TextAreaBase(f.text).Placeholder(label).Lines(3, 7)
			if f.card != nil {
				in.OnChange(func() { f.edits++ })
				var mark string
				var caret int
				in.ObserveInput(func(ev ui.InputEvent) {
					if ev.Kind == ui.InputCompose && (ev.Text != "" || in.Composing()) {
						if !in.Composing() || ev.Text != mark || ev.Caret != caret {
							f.edits++
						}
						mark, caret = ev.Text, ev.Caret
					}
				})
			}
			in.Label(label).Style(s.Padding(0, 18), face(workFont), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3), s.Dynamic(func() s.Attr {
				switch {
				case cramped():
					return s.Of(s.Height(max(44, whole())), s.NoShrink(true), face(font.Body))
				case typing():
					return s.Of(s.Height(whole()), s.NoShrink(true))
				}
				return s.Of(s.MinHeight(3*line()), s.MaxHeight(7*line()+0.5))
			}))
		})
		hold.OnPress(func(down bool) {
			if !down {
				in.Focus()
			}
		})
		if ui.Untrack(f.text.Get) == "" || ui.Untrack(typing) {
			in.AutoFocus()
		}
		keepCaret(in)
		covered := func() bool { return f.more.Get() || f.agents.Get() }
		hold.Children(func() {
			ui.Show(covered, func() {
				if in.Composing() {
					hold.Focus(ui.FocusOptions{PreventScroll: true})
				}
				draft := menuDraft{TextSnapshot: ui.NewTextBuffer(f.text.Peek()).Snapshot()}
				start, end := in.TextSelection()
				draft.selection.Range = ui.TextInputRange{Start: draft.UTF16Offset(start), End: draft.UTF16Offset(end)}
				ui.Box().TextInputClient(draft).Label(label).Style(s.Position(s.Absolute)).AutoFocus(ui.FocusOptions{PreventScroll: true})
			})
		})
		in.IgnoreInput(covered)
		in.OnSubmit(func() {
			if !f.choosing() && !in.Composing() {
				a.startWork(v)
			}
		})
		a.newExtras(v)
		busy := func() bool { return v.Get().busy != "" }
		if a.hasPlus() || a.Hooks.Dictate != nil {
			ui.Show(func() bool { return !typing() }, func() {
				row(s.Padding(0, 6, 6, 6)).Children(func() {
					if a.hasPlus() {
						iconButton("plus", "Add pictures or files", func() { a.plus(a.plusOfNew()) }).Disabled(busy)
					}
					if a.Hooks.Dictate != nil {
						iconButton("mic", "Speak", a.askVoice).Disabled(busy)
					}
				})
			})
		}
	})
	return in
}

type menuDraft struct {
	ui.TextSnapshot
	selection ui.TextInputSelection
}

func (d menuDraft) Selection() ui.TextInputSelection                          { return d.selection }
func (menuDraft) MarkedRange() (ui.TextInputRange, bool)                      { return ui.TextInputRange{}, false }
func (menuDraft) ReplaceText(*ui.TextInputRange, string)                      {}
func (menuDraft) SetMarkedText(*ui.TextInputRange, string, ui.TextInputRange) {}
func (menuDraft) UnmarkText()                                                 {}
func (menuDraft) BoundsForRange(ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	return ui.Rect{}, ui.TextInputRange{}, false
}
func (menuDraft) IndexForPoint(ui.Point) (int, bool) { return 0, false }

// keepCaret shows the caret again when the box of a text area gets another
// height, as when the keyboard comes up. MyGo does that after typing only.
func keepCaret(in *ui.TextAreaElement) {
	size := in.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(_, _ float32) {
		if start, end := in.TextSelection(); start == end && !in.Composing() {
			in.SetTextSelection(start, end)
		}
	})
}

// newExtras are the pictures and files of the work, and the question before the first use
// of the voice.
func (a *App) newExtras(v *ui.Memo[newView]) {
	f := a.form
	column(s.PaddingX(12)).Children(func() {
		a.pictureStrip(func() []picture { return f.pics }, func(id int) {
			a.change(func() { f.pics = slices.DeleteFunc(slices.Clone(f.pics), func(p picture) bool { return p.id == id }) })
		})
		a.fileChips(func() []sentFile { return f.files }, func(x sentFile) func() { return a.opensFile(x, false) }, func(i int) {
			gone := f.files[i]
			a.change(func() { f.files = slices.Delete(slices.Clone(f.files), i, i+1) })
			if gone.here() {
				go a.Hooks.Files.Drop([]files.Taken{gone.taken()})
			}
		})
	})
	ui.Watch(func() string { return v.Get().Machine }, func(now, _ string) {
		left := slices.DeleteFunc(slices.Clone(f.files), func(x sentFile) bool { return !x.here() && x.Machine != now })
		if n := len(f.files) - len(left); n > 0 {
			a.change(func() {
				f.files, f.note = left, "Removed "+countOf(n, "file", "files")+" of another machine. The agent on "+now+" cannot read them."
			})
		}
	})
	ui.Show(func() bool { return v.Get().voice }, a.voiceQuestion)
}

// startWork starts the agent when there is work for it.
func (a *App) startWork(v *ui.Memo[newView]) {
	if ui.Untrack(func() bool { return a.somethingToDo(v) }) {
		a.startNew()
	}
}

// startButton is Start with its word. Without work it opens the agent alone, and
// brief leaves out the name that shows beside it.
func (a *App) startButton(v *ui.Memo[newView], brief bool, in *ui.TextAreaElement, review func() bool) ui.Element {
	f := a.form
	word := func(brief bool) func() string {
		return func() string {
			n := v.Get()
			switch {
			case n.starting:
				return "Starting"
			case review():
				if brief {
					return "View"
				}
				return "View text"
			case in.Composing() || n.pictures+n.files > 0 || strings.TrimSpace(a.form.text.Get()) != "":
				return "Start"
			case brief || n.harness == "":
				return "Open"
			}
			return "Open " + n.agent
		}
	}
	type press struct {
		aim, word, text string
		edits           uint64
	}
	c := ui.Current()
	return button(word(brief), lookMain, func() {
		if ui.Untrack(review) {
			f.shut()
			return
		}
		if in.Composing() {
			c.Blur()
		}
		a.startNew()
	}).Label(word(false)).Disabled(func() bool { return !v.Get().ready }).PressKey(func() press {
		return press{a.startAim(), word(false)(), f.text.Peek(), f.edits}
	})
}

// newChoices are the agent, the folder and the copy, one touch each.
func (a *App) newChoices(v *ui.Memo[newView]) {
	column(s.PaddingBottom(16)).Children(func() {
		section("Agent", "").Style(s.PaddingTop(14))
		a.agentChips(v)
		note := func() string {
			n := v.Get()
			switch {
			case n.loading:
				return "Reading the agents on " + n.Machine
			case n.warns || n.unplaced || n.problem != "":
				return ""
			}
			return n.note
		}
		ui.Show(func() bool { return note() != "" }, func() { txt(note, font.Small, tone.Text3).Style(s.PaddingTop(8)) })
		out := func() string {
			for _, r := range a.agentRows(v) {
				if r.out && r.on {
					return r.harness
				}
			}
			return ""
		}
		ui.Show(func() bool { return out() != "" }, func() {
			row(s.PaddingTop(8)).Children(func() { button("Sign in", lookPlain, func() { a.signIn(ui.Untrack(out)) }) })
		})
		section("Start in", "").Style(s.PaddingTop(14))
		a.placeChips(v)
		ui.Show(func() bool { return v.Get().Folder != "" }, func() {
			txt(func() string { p := v.Get().place; return p.Machine + " · " + tilde(p.Folder) }, font.Small, tone.Text3).Style(s.PaddingTop(8))
		})
		ui.Show(func() bool { return v.Get().canCopy }, func() {
			ui.Box().Style(s.Height(8))
			a.copySwitch(true)
		})
	})
}

// pickChip is a choice of a few that shows whole.
func pickChip(label func() string, on func() bool, fn func()) ui.Element {
	return tap(label, fn).AccessSelected(on).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9), s.MinHeight(44), s.MaxWidth(s.Percent(100)), s.NoShrink(false), s.Padding(6, 16), s.Radius(chipRadius), s.Background(func() s.Color {
		if on() {
			return tone.Fill2
		}
		return tone.Fill
	}))
}

func pickChips(content func()) { row(s.Gap(8), s.Wrap(true)).Children(content) }

func (a *App) agentChips(v *ui.Memo[newView]) {
	rows := ui.NewMemoFunc(func() []agentRow {
		out := a.agentRows(v)
		if n := v.Get(); len(out) == 0 {
			out = append(out, agentRow{harness: n.harness, name: n.agentWord(), on: true})
		}
		return out
	}, slices.Equal)
	pickChips(func() {
		ui.For(rows, func(r agentRow) string { return r.harness }, func(r agentRow) {
			pickChip(fixed(r.label()), func() bool { return r.on }, func() { a.chooseAgent(r.harness) }).Children(func() {
				sign := tile(r.harness, 24, lampOff, tone.Sheet)
				name := line(r.name, font.Button, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
				if r.out {
					sign.Style(s.Opacity(0.45))
					name.Style(s.Opacity(0.55))
				}
				if r.bar && r.left < 0.1 {
					txt(strconv.Itoa(int(r.left*100+0.5))+"%", font.Small, tone.Need)
				}
			})
		})
	})
}

func (a *App) placeChips(v *ui.Memo[newView]) {
	places := ui.NewMemoFunc(func() []place { return v.Get().places }, slices.Equal)
	pickChips(func() {
		ui.For(places, func(p place) place { return p }, func(p place) {
			name := func() string {
				same := 0
				for _, o := range places.Get() {
					if path.Base(o.Folder) == path.Base(p.Folder) {
						same++
					}
				}
				if same > 1 {
					return path.Base(p.Folder) + " · " + p.Machine
				}
				return path.Base(p.Folder)
			}
			pickChip(fixed(path.Base(p.Folder)+", "+p.Machine+" · "+tilde(p.Folder)), func() bool { return v.Get().place == p }, func() { a.choosePlace(p) }).Children(func() {
				Icon("folder", 18, tone.Text2)
				line(name, font.Button, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
			})
		})
		pickChip(fixed("Another folder"), func() bool { return false }, a.openPlaces).Children(func() {
			txt("Another folder", font.Button, tone.Text2)
		})
	})
}

// terminalInstead opens a terminal in the folder of the form. With huge text it
// scrolls with the choices, so that they keep their room.
func (a *App) terminalInstead(v *ui.Memo[newView]) {
	tap("Open a terminal instead", func() { a.openTerminal(v.Peek().place, nil) }).
		Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.MinHeight(48), s.Radius(controlRadius), s.PaddingX(8), s.NoShrink(false), s.MinWidth(0)).Children(func() {
		Icon("terminal", 20, tone.Text2)
		txt("Open a terminal instead", font.Button, tone.Text2).Style(s.Shrink(1), s.MinWidth(0))
	})
}

// newFoot is Start at the bottom, and what the person must know before it.
func (a *App) newFoot(v *ui.Memo[newView], start func(bool) ui.Element) {
	size := ui.Current().Size()
	beside := func() bool { return size.Get().Width >= 600 && a.scale() < largeText || size.Get().Height < 480 }
	inFoot := func() bool { return a.scale() < hugeText }
	column(s.Gap(4), s.PaddingTop(4), s.PaddingBottom(func() float32 {
		if a.inMiddle() {
			return 16
		}
		return 4
	})).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(-margin), s.Right(-margin), s.Top(-20), s.Height(20), ui.GradientFill(ui.LinearGradient{From: tone.Sheet.Alpha(0), To: tone.Sheet, Angle: 180})).IgnoreInput(true)
		column(s.Gap(4)).Children(func() { a.newNotes(v, notesFoot) })
		ui.Show(func() bool { return v.Get().away }, func() {
			a.tryAgain(lookMain)
		}, func() {
			ui.Show(beside, func() {
				row(s.Gap(12), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Show(inFoot, func() { a.terminalInstead(v) }, func() { ui.Box() })
					start(false).Style(s.MinWidth(170))
				})
			}, func() {
				start(false)
				ui.Show(inFoot, func() { a.terminalInstead(v) })
			})
		})
	})
}

func (a *App) machinesInChoice(v *ui.Memo[newView]) func() bool {
	room := a.newRoom()
	return func() bool { return a.keyboardUp() && len(v.Get().others) > 0 && room() < 220*a.scale() }
}

// newChoice shows a choice in place of the text. The text stays below it, with
// the keyboard.
func (a *App) newChoice(v *ui.Memo[newView]) {
	f := a.form
	ui.ScrollView().KeepFocus().OverlayShortcut(0, ui.KeyEscape, f.shut).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Radius(boxRadius), s.Background(tone.Sheet)).Children(func() {
		column(s.Padding(8, margin, 16, margin), s.Gap(12)).Children(func() {
			ui.Show(f.agents, func() {
				ui.Show(a.machinesInChoice(v), func() { a.newNotes(v, notesLine) }, func() { a.agentList(v) })
			})
			ui.Show(f.places, a.folderPage)
			ui.Show(f.more, func() { a.moreList(v) })
		})
	})
}

func (a *App) moreList(v *ui.Memo[newView]) {
	f := a.form
	pick := func(fn func()) func() { return func() { f.shut(); fn() } }
	column().Children(func() {
		if a.hasPlus() {
			b := a.plusOfNew()
			machine, dir := "", ""
			ui.Untrack(func() bool { machine, dir = b.from(); return true })
			a.plusRows(b, machine, dir, a.clipNow(), func(list []fileChoice) {
				for _, c := range list {
					choiceRow(c.icon, fixed(c.name), fixed(""), nil, pick(c.run))
				}
			})
		}
		if a.Hooks.Dictate != nil {
			choiceRow("mic", fixed("Speak"), fixed(""), nil, pick(a.askVoice))
		}
		ui.Show(func() bool { return v.Get().canCopy }, func() { a.copyRow() })
		choiceRow("terminal", fixed("Open a terminal instead"), fixed(""), nil, func() { a.openTerminal(v.Peek().place, nil) })
	})
}

func (a *App) newBeside() bool {
	return a.inMiddle() && a.keyboardUp() && a.newRoom()() < 2*(touch+12)
}

// newLine is the one line over the keyboard. Its words leave when the room is
// small: first the name of the agent, then the folder. Start never leaves.
func (a *App) newLine(v *ui.Memo[newView], cramped, hasHead func() bool, start func(bool) ui.Element) {
	f, size, safe, tight, big := a.form, ui.Current().Size(), ui.Current().SafeArea(), tightOver(), textSize(font.Button)
	words := func(t string) float32 { return float32(len([]rune(t))) * big() * 0.56 }
	const (
		plus = 44
	)
	room := func() float32 {
		w := size.Get().Width
		if a.newBeside() {
			return 0
		}
		if a.inMiddle() {
			w = a.dialogWidth(tight(), size.Get(), safe.Get()) - 8
		}
		return w - 2*margin + 8
	}
	rest := func() float32 {
		w := room() - (36 + words("Start")) - 16
		if !hasHead() {
			w -= 44 + 8
		}
		return w
	}
	short := func() float32 { return 24 + min(words(a.folderName(v)), 60*a.scale()) }
	more := func() bool { return a.newBeside() || rest() >= 58+short()+plus+8 }
	left := func() float32 {
		if more() {
			return rest() - plus - 8
		}
		return rest()
	}
	folder := func() float32 { return 50 + min(words(a.folderName(v)), 130*a.scale()) }
	who := func() bool { return left() >= 80+words(v.Get().agentWord())+folder() }
	machines := a.machinesInChoice(v)
	inline := func() bool { return a.inMiddle() && cramped() && machines() }
	reason := func() string {
		if v.Get().unplaced {
			return "Machine away"
		}
		return "No agent"
	}
	where := func() bool {
		if inline() {
			return left() >= 26+words(reason())+folder()
		}
		return left() >= 58+24+30*a.scale()
	}
	compact := func() bool { return inline() && !where() }
	gap := func() float32 {
		if compact() || a.newBeside() {
			return 4
		}
		return 8
	}
	arrow := func() bool { return !compact() && left() >= 80+folder() }
	pick := func() bool { return left() >= 80+short() }
	copies := func() bool {
		return v.Get().canCopy && who() && left() >= 80+words(v.Get().agentWord())+folder()+words("Work on a copy")+90
	}
	pad := func() float32 {
		if cramped() || tight() {
			return 4
		}
		return 8
	}
	below := func() float32 {
		if a.inMiddle() && !cramped() {
			return 12
		}
		return pad()
	}
	choose := func() {
		tap("Choose another machine", func() { f.choose(f.agents) }).KeepFocus().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinHeight(44)).Children(func() {
			txt(reason, font.Small, tone.Err)
			Icon("chevron-right", 18, tone.Text2)
		})
	}
	column(s.PaddingTop(pad), s.PaddingBottom(below)).Children(func() {
		ui.Show(machines, func() {
			ui.Show(func() bool { return !inline() && !f.choosing() }, choose)
		}, func() {
			column(s.Gap(4)).Children(func() { a.newNotes(v, notesLine) })
		})
		row(s.Gap(gap), s.MarginX(-4)).Children(func() {
			ui.Show(func() bool { return !hasHead() }, func() {
				ui.Show(f.choosing, func() { iconButton("chevron-left", "Back to the text", f.shut) }, func() {
					iconButton("x", "Close", func() { a.newOpen.Set(false) })
				})
			})
			ui.Show(inline, choose, func() { a.agentPill(v, who, pick, func() { f.choose(f.agents) }) })
			a.folderPill(v, where, arrow, func() {
				if f.places.Peek() {
					f.shut()
					return
				}
				f.shut()
				a.openPlaces()
			}).Style(s.MinWidth(44), s.Justify(s.Center))
			ui.Show(more, func() { iconButton("plus", "More", func() { f.choose(f.more) }).Style(s.Size(s.Px(plus), s.Px(48))) })
			ui.Show(copies, func() { a.copySwitch(false) })
			ui.Box().Style(s.Grow(1), s.MarginLeft(func() float32 { return -gap() }))
			start(true).Style(s.PaddingX(func() float32 {
				if a.newBeside() {
					return 10
				}
				return 18
			}), s.PaddingY(func() float32 {
				if cramped() {
					return 4
				}
				return 12
			}), s.MinHeight(48))
		})
	})
}

// homeBox is the text box on Home, with the folder, the agent and Start in it.
// The text is the one of New. Without room beside the arrow the folder and the
// agent get a line of their own, and there the name of the folder gets shorter.
func (a *App) homeBox(v *ui.Memo[newView]) {
	f, full, big := a.form, a.homeRoom(), textSize(font.Button)
	a.holdPlace()
	words := func(t string) float32 { return float32(len([]rune(t))) * big() * 0.62 }
	room := func() float32 { return full() - 2*margin - 12 - 6 }
	agentNeed := func() float32 { return 57 + words(v.Get().agentWord()) }
	folderNeed := func() float32 {
		if f.copy.Get() {
			return 24 + 25 + words(a.folderName(v))
		}
		return 24 + words(a.folderName(v))
	}
	pillsNeed := func() float32 { return folderNeed() + 6 + agentNeed() }
	least := func() float32 { return min(folderNeed(), 24+words("a-name")) + 6 + agentNeed() }
	beside := float32(48 + 8)
	if a.Hooks.Dictate != nil {
		beside += 48
	}
	page, work := sheetRoom(), textSize(workFont)
	apart := func() bool { return room()-beside < pillsNeed() }
	short := func() bool {
		return apart() && page()-composerPills < 2*work()*workFont.Line/workFont.Size+composerPad
	}
	large := func() bool { return apart() && !short() }
	chevrons := func() bool {
		if short() {
			return false
		}
		if large() {
			return room() >= least()+46
		}
		return room()-beside >= pillsNeed()+46
	}
	named := func() bool { return !short() }
	column(raisedStyle, s.Radius(boxRadius), s.Padding(6)).Children(func() {
		in := roundText(func() *ui.TextAreaElement {
			in := ui.TextAreaBase(f.text).Placeholder("Describe the work").Lines(1, 4)
			in.Label("Describe the work").Style(s.PaddingX(14), face(workFont), s.MaxHeight(a.composerHeight(large, workFont)), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
			return in
		})
		in.OnFocus(func(on bool) {
			if on {
				a.readOffers()
			}
		})
		keepCaret(in)
		in.OnSubmit(func() { a.startWork(v) })
		a.newExtras(v)
		pills := func() {
			a.folderPill(v, named, chevrons, a.openPlaces)
			a.agentPill(v, named, chevrons, func() { f.agents.Set(true) })
		}
		ui.Show(large, func() {
			row(s.Gap(6), s.Wrap(func() bool { return room() < least() }), s.PaddingTop(4)).Children(pills)
		})
		row(s.PaddingTop(4)).Children(func() {
			ui.Show(func() bool { return !large() }, func() { row(s.Gap(6), s.Shrink(1), s.MinWidth(0)).Children(pills) })
			ui.Box().Style(s.Grow(1))
			if a.Hooks.Dictate != nil {
				iconButton("mic", "Speak", a.askVoice).Disabled(func() bool { return v.Get().busy != "" })
			}
			a.startArrow(v)
		})
	})
}

func pillStyle() s.Attr {
	return s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.MinHeight(48), s.Padding(0, 12), s.Radius(controlRadius), s.Background(tone.Fill), s.MinWidth(0))
}

func (v newView) agentWord() string { return cmp.Or(v.agent, "Agent") }

// agentPill is the agent that does the work. A touch leads to the others.
func (a *App) agentPill(v *ui.Memo[newView], named, arrow func() bool, fn func()) {
	tap(func() string {
		if v.Get().agent == "" {
			return "Choose an agent"
		}
		return "Agent: " + v.Get().agent
	}, fn).Disabled(func() bool { return v.Get().away }).Style(pillStyle()).Children(func() {
		ui.DynamicOn(func() string { return v.Get().harness }, func(h string) { tile(h, 26, lampOff, tone.Raised) })
		ui.Show(named, func() {
			line(func() string { return v.Get().agentWord() }, font.Button, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
		})
		ui.Show(arrow, func() { Icon("chevron-down", 16, tone.Text2) })
	})
}

// connectsWords is what New says while the link comes back by itself.
const connectsWords = "tuios is connecting. Your text stays here."

// nothingAnswers is New while no machine is connected.
func (a *App) nothingAnswers(v *ui.Memo[newView]) {
	away := ui.NewMemoFunc(func() []place {
		a.on()
		a.clock.Get()
		var out []place
		for _, m := range a.snap.Machines {
			if m.Advice = ""; m.Name != "" {
				out = append(out, place{m.Name, cmp.Or(a.lastSeen(m), machineWords(m))})
			}
		}
		if len(out) > homeShown {
			out = out[:homeShown]
		}
		return out
	}, slices.Equal)
	column(s.Gap(16), s.Padding(4, 0)).Children(func() {
		txt(func() string {
			if v.Get().connects {
				return connectsWords
			}
			return "No machine answers now. Start one, then try again. Your text stays here."
		}, font.Body, tone.Text2)
		column(s.Gap(12)).Children(func() {
			ui.For(away, func(m place) string { return m.Machine }, func(m place) {
				row(s.Gap(14), s.Align(s.Start)).Children(func() {
					Icon("laptop", 20, tone.Text2)
					column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						line(m.Machine, font.Name, tone.Text)
						txt(m.Folder, font.Line, tone.Text2)
					})
				})
			})
			ui.Show(func() bool { a.on(); return len(a.snap.Machines) > homeShown }, func() {
				txt(func() string { a.on(); return "And " + itoa(len(a.snap.Machines)-homeShown) + " more" }, font.Line, tone.Text2).Style(s.PaddingLeft(34))
			})
		})
	})
}

// homeRoom is the width of Home, which is a list on a tablet.
func (a *App) homeRoom() func() float32 {
	size := ui.Current().Size()
	return func() float32 {
		switch {
		case a.hasList():
			return a.listWidth()
		case a.wide():
			return size.Get().Width - railWidth
		}
		return size.Get().Width
	}
}

// somethingToDo reports whether the box on Home has work that can start. An
// empty box is always there, so it starts nothing.
func (a *App) somethingToDo(v *ui.Memo[newView]) bool {
	n := v.Get()
	return n.ready && (n.pictures+n.files > 0 || strings.TrimSpace(a.form.text.Get()) != "")
}

// folderPill is the folder that the agent starts in. A touch leads to the
// others.
func (a *App) folderPill(v *ui.Memo[newView], named, arrow func() bool, fn func()) ui.Element {
	f := a.form
	name := func() string { return a.folderName(v) }
	return tap(func() string {
		p := v.Get()
		switch {
		case p.Folder == "":
			return "Choose a folder"
		case f.copy.Get():
			return "Folder: a copy of " + name() + " on " + p.Machine
		}
		return "Folder: " + name() + " on " + p.Machine
	}, fn).Disabled(func() bool { return v.Get().away }).Style(pillStyle(), s.Shrink(1), s.NoShrink(false)).Children(func() {
		ui.Show(func() bool { return f.copy.Get() || !named() }, func() {
			ui.Show(f.copy, func() { Icon("copy", 18, tone.Text2) }, func() { Icon("folder", 18, tone.Text2) })
		})
		ui.Show(named, func() { line(name, font.Button, tone.Text).Style(s.Shrink(1), s.MinWidth(0), s.MaxLines(1)) })
		ui.Show(arrow, func() { Icon("chevron-down", 16, tone.Text2) })
	})
}

func (a *App) folderName(v *ui.Memo[newView]) string {
	if p := v.Get().Folder; p != "" {
		return path.Base(p)
	}
	return "Folder"
}

// startArrow is Start on Home.
func (a *App) startArrow(v *ui.Memo[newView]) {
	on := func() bool { return a.somethingToDo(v) }
	tap(func() string {
		if v.Get().starting {
			return "Starting"
		}
		return "Start"
	}, func() { a.startWork(v) }).PressKey(a.startAim).Disabled(func() bool { return !on() }).DimDisabled(false).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
		if on() {
			return tone.PrimBg
		}
		return tone.Fill
	}), s.Disabled(s.Opacity(1))).Children(func() {
		ui.Icon(icon("arrow-up")).Style(s.Size(s.Px(20)), s.TextColor(func() s.Color {
			if on() {
				return tone.PrimFg
			}
			return tone.Text3
		}))
	})
}

// composerRow is the height under the text on Home, composerPills that height with
// the pills on a row of their own, and composerPad the room over and under the
// text.
const (
	composerRow   = 84
	composerPills = composerRow + 54
	composerPad   = 20
)

// roundText puts the room over and under a text around its text area. Inside, the
// room moves with the text, and a line shows cut. A touch there is a touch on the
// text.
func roundText(area func() *ui.TextAreaElement) (in *ui.TextAreaElement) {
	hold := column(s.PaddingTop(12), s.PaddingBottom(composerPad-12)).Children(func() { in = area() })
	hold.OnPress(func(down bool) {
		if !down {
			in.Focus()
		}
	})
	return in
}

// composerHeight is the most that the text takes, so that Start stays in sight
// over the keyboard. It is a number of whole lines, so that none shows cut.
func (a *App) composerHeight(large func() bool, f appui.Font) func() s.Length {
	room, size := sheetRoom(), textSize(f)
	return func() s.Length {
		below, line := float32(composerRow), size()*f.Line/f.Size
		if large() {
			below = composerPills
		}
		lines := max(int((room()-below-composerPad)/line), 1)
		return s.Px(float32(lines)*line + 0.5)
	}
}

// ownLine reports whether the button of the agent has a line of its own, as its
// words do not fit beside the others.
func (a *App) ownLine() bool {
	return a.scale() >= largeText && a.lay.Get().Width == appui.Compact && !a.side.Get()
}

// plusOfNew is the box of New, as the menu of the plus fills it.
func (a *App) plusOfNew() plusBox {
	f := a.form
	return plusBox{
		pics:  func() []picture { return f.pics },
		files: func() []sentFile { return f.files },
		from: func() (string, string) {
			at := a.newViewNow().place
			return at.Machine, at.Folder
		},
		busy:  func() bool { return f.busy != "" },
		begin: func(words string) { a.change(func() { f.busy, f.note = words, "" }) },
		end: func(pics []picture, list []sentFile, note string) {
			a.change(func() { f.pics, f.files, f.note, f.busy = pics, list, note, "" })
		},
	}
}

// askVoice asks once before the voice of the person goes to the speech service
// of the device.
func (a *App) askVoice() {
	if a.form.kept.Voice {
		a.hear()
		return
	}
	a.change(func() { a.form.asksVoice = true })
}

func (a *App) hear() {
	f := a.form
	a.change(func() { f.asksVoice, f.busy, f.note = false, "Listening", "" })
	a.dictate(func(words string) {
		a.change(func() {
			f.busy = ""
			if words = strings.TrimSpace(words); words == "" {
				f.note = "No speech recorded. Type instead."
				return
			}
			text := f.text.Peek()
			if text != "" && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, "\n") {
				text += " "
			}
			f.text.Set(text + words)
		})
	})
}

func (a *App) voiceQuestion() {
	column(s.Gap(8), s.Padding(8, 12)).Children(func() {
		txt("The speech service of this device can send your voice to its maker.", font.Small, tone.Text2)
		row(s.Gap(8), s.Justify(s.End)).Children(func() {
			button("Cancel", lookQuiet, func() { a.change(func() { a.form.asksVoice = false }) })
			button("Speak", lookPlain, func() {
				a.form.kept.Voice = true
				a.keepForm()
				a.hear()
			})
		})
	})
}

// notesAt is where the notes of New show.
type notesAt int

const (
	// notesFoot is over Start at the bottom of New, where the page says by itself
	// that no machine answers.
	notesFoot notesAt = iota
	notesLine
	notesHome
)

// newNotes says near Start why the agent cannot start, or what the person must
// know before.
func (a *App) newNotes(v *ui.Memo[newView], at notesAt) {
	words := func() string {
		n := v.Get()
		switch {
		case n.busy != "":
			return n.busy
		case n.said != "":
			return n.said
		case n.denied != "":
			return n.denied
		case n.problem != "":
			return n.problem
		case n.away && n.connects && at == notesLine:
			return connectsWords
		case n.away && at == notesLine:
			return "No machine answers now. Start one, then try again."
		case n.warns || n.unplaced:
			return n.note
		}
		return ""
	}
	color := func() s.Color {
		if n := v.Get(); n.busy == "" && (n.said != "" || n.problem != "") {
			return tone.Err
		}
		return tone.Text3
	}
	inset, below := float32(0), float32(8)
	if at == notesHome {
		inset, below = 8, 0
	}
	says := func() {
		ui.Text(words).Style(face(font.Small), s.TextColor(color), s.PaddingX(inset), s.Grow(1), s.MinWidth(0), s.Basis(func() s.Length {
			if a.scale() >= largeText {
				return s.Percent(100)
			}
			return s.Px(0)
		})).Role(ui.RoleStatus)
	}
	denied := func() bool { n := v.Get(); return n.denied != "" && n.busy == "" && n.said == "" }
	allow := func() {
		button(howToAllow, lookPlain, func() {
			n := v.Peek()
			a.offerAccess(n.Machine, appui.Grant{Missing: n.missing, Table: n.table})
		})
	}
	ui.Show(func() bool { return words() != "" }, func() {
		row(s.Gap(8), s.PaddingBottom(below), s.Wrap(func() bool { return a.scale() >= largeText })).Children(func() {
			says()
			ui.Show(denied, allow)
		})
	})
	const most = 3
	many := func() bool { return len(v.Get().others) > most }
	others := ui.NewMemoFunc(func() []place {
		if many() {
			return v.Get().others[:most-1]
		}
		return v.Get().others
	}, slices.Equal)
	ui.Show(func() bool { return len(others.Get()) > 0 }, func() {
		row(s.Gap(8), s.Wrap(true), s.PaddingTop(4), s.PaddingBottom(below)).Children(func() {
			ui.For(others, func(p place) place { return p }, func(p place) {
				button("Use "+p.Machine, lookPlain, func() {
					a.form.agents.Set(false)
					a.choosePlace(p)
				})
			})
			ui.Show(many, func() {
				button("Another machine", lookPlain, func() {
					a.form.agents.Set(false)
					a.openPlaces()
				})
			})
		})
	})
}

// choiceRow is a row of a sheet: an icon, a name, small words after it and a
// check when it is the one in use. Without on it leads somewhere.
func choiceRow(icon string, name, words func() string, on func() bool, fn func()) ui.Element {
	el := tap(func() string {
		if w := words(); w != "" {
			return name() + ", " + w
		}
		return name()
	}, fn).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.MinHeight(52), s.PaddingX(8), s.MarginX(-8), s.Radius(14), s.Disabled(s.Opacity(1))).Children(func() {
		ui.Box().Style(s.NoShrink(true), dimStyle).Children(func() { Icon(icon, 20, tone.Text2) })
		scale := textScale()
		row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.GapX(10), s.Wrap(func() bool { return scale() >= largeText }), s.Justify(s.Start)).Children(func() {
			line(name, font.Name, tone.Text).Style(s.NoShrink(true), s.MaxWidth(func() s.Length {
				if scale() >= largeText || words() == "" {
					return s.Percent(100)
				}
				return s.Percent(75)
			}), dimStyle)
			under := line[func() string]
			if w := ui.Untrack(words); strings.HasPrefix(w, "~") || strings.HasPrefix(w, "/") {
				under = pathLine[func() string]
			}
			under(words, font.Line, tone.Text2).Style(s.Shrink(1000), s.MinWidth(0))
		})
		if on == nil {
			Icon("chevron-right", 18, tone.Text3)
			return
		}
		ui.Show(on, func() { Icon("check", 20, tone.Text) })
	})
	if on != nil {
		el.AccessSelected(on)
	}
	return el
}

func (a *App) copyRow() {
	f := a.form
	ui.SwitchBase(f.copy).Label("Work on a copy").Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.MinHeight(64), s.PaddingX(8), s.MarginX(-8), s.Radius(14), pressStyle).Children(func() {
		Icon("copy", 20, tone.Text2)
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
			txt("Work on a copy", font.Name, tone.Text)
			txt(a.copyWords, font.Small, tone.Text3)
		})
		switchFace(f.copy.Get)
	})
}

// copySwitch is Work on a copy without an icon, with the line that says what it
// does or in one line.
func (a *App) copySwitch(whole bool) {
	f := a.form
	ui.SwitchBase(f.copy).Label("Work on a copy").Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(48), s.PaddingX(6), s.MarginX(-6), s.Radius(14), pressStyle).Children(func() {
		if !whole {
			txt("Work on a copy", font.Line, tone.Text).Style(s.NoWrap(true), s.NoShrink(true))
			switchFace(f.copy.Get)
			return
		}
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1), s.PaddingY(8)).Children(func() {
			txt("Work on a copy", font.Name, tone.Text)
			txt(a.copyWords, font.Small, tone.Text3)
		})
		switchFace(f.copy.Get)
	})
}

// copyWords say what the agent does to the files.
func (a *App) copyWords() string {
	a.on()
	if p := a.placeOf(); a.form.copy.Get() && p.Folder != "" {
		return "Your files in " + path.Base(p.Folder) + " stay as they are"
	}
	return "The agent changes your files"
}

// switchFace is the track and the knob of a switch.
func switchFace(on func() bool) {
	at := ui.AnimateTo(func() float32 {
		if on() {
			return 20
		}
		return 0
	}, overSpring)
	pick := func(yes, no s.Color) func() s.Color {
		return func() s.Color {
			if on() {
				return yes
			}
			return no
		}
	}
	ui.Box().Style(s.Width(48), s.Height(28), s.NoShrink(true), s.Radius(14), ui.Animate(colorMove), s.Background(pick(tone.PrimBg, tone.Fill2))).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Left(3), ui.LivePose(ui.AnimatedPose{X: at}), s.Size(s.Px(22)), s.Radius(11), s.Background(pick(tone.PrimFg, tone.White)))
	})
}

// agentRow is an agent program as the list shows it.
type agentRow struct {
	harness, name, words string
	left                 float32
	bar, out, on         bool
}

// label is the row as a screen reader says it.
func (r agentRow) label() string {
	if r.words == "" {
		return r.name
	}
	return r.name + ", " + r.words
}

// agentRows are the agent programs of the machine that the agent starts on.
func (a *App) agentRows(v *ui.Memo[newView]) []agentRow {
	a.on()
	now := v.Get()
	o := a.form.offers[now.Machine]
	if o == nil {
		return nil
	}
	var out []agentRow
	for _, g := range o.Agents {
		r := agentRow{harness: g.Harness, name: g.Label(), out: g.SignedIn == "no", on: g.Harness == now.harness}
		switch {
		case r.out:
			r.words = "Not signed in on " + now.Machine
		case g.Quota != nil:
			r.words, r.left, r.bar = g.Quota.Words(a.now()), g.Quota.Share(), true
		case g.UsageLimit:
			r.words = "At its usage limit"
		}
		out = append(out, r)
	}
	return out
}

// agentList is the choice of who does the work.
func (a *App) agentList(v *ui.Memo[newView]) {
	rows := ui.NewMemoFunc(func() []agentRow { return a.agentRows(v) }, slices.Equal)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		column().Children(func() {
			ui.For(rows, func(r agentRow) string { return r.harness }, a.agentChoice)
		})
	}, func() {
		txt(func() string {
			n := v.Get()
			if n.loading {
				return "Reading the agents on " + n.Machine
			}
			return n.problem
		}, font.Body, tone.Text2)
	})
}

func (a *App) agentChoice(r agentRow) {
	row(s.Gap(8)).Children(func() {
		face := tap(r.label(), func() { a.chooseAgent(r.harness) }).Disabled(r.out).AccessSelected(r.on)
		face.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.Grow(1), s.Basis(0), s.MinWidth(0), s.NoShrink(false), s.Padding(12, 8), s.MarginLeft(-8), s.Radius(16), s.Disabled(s.Opacity(1))).Children(func() {
			tile(r.harness, 36, lampOff, tone.Sheet).Style(dimStyle)
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				line(r.name, font.Name, tone.Text).Style(dimStyle)
				if r.words != "" {
					txt(r.words, font.Line, tone.Text2)
				}
				if r.bar {
					quotaBar(r.left)
				}
			})
			if !r.out {
				ui.Box().Style(s.Size(s.Px(20)), s.NoShrink(true)).Children(func() {
					if r.on {
						Icon("check", 20, tone.Text)
					}
				})
			}
		})
		if r.out {
			button("Sign in", lookPlain, func() { a.signIn(r.harness) })
		}
	})
}

// signIn opens the program of an agent in a terminal, where it asks the person
// to sign in.
func (a *App) signIn(harness string) {
	p := ui.Untrack(a.newViewNow).place
	o := a.form.offers[p.Machine]
	if o == nil {
		return
	}
	if g, ok := o.Agent(harness); ok {
		o.at = o.at.Add(-offerFresh)
		a.openTerminal(p, []string{g.Command})
	}
}

func (a *App) openPlaces() {
	a.change(func() { a.form.browse = folderList{} })
	a.form.query.Set("")
	a.form.places.Set(true)
}

// folderPage finds a folder: the last ones of each machine, a path that the
// person types, or a look into the folders of a machine. The choices of New keep the
// focus in its text, so the search takes it by itself.
func (a *App) folderPage() {
	f := a.form
	browsing := ui.NewMemo(func() bool { a.on(); return f.browse.Machine != "" })
	ui.Show(browsing, a.browsePage, func() {
		hint := "Find a folder or a path"
		if fewLetters(ui.Current().Size().Peek().Width, ui.Untrack(a.scale)) {
			hint = "Folder or path"
		}
		in := field(f.query, hint, "search")
		in.Label("Find a folder or a path")
		list := column()
		if a.newOpen.Peek() {
			ui.Watch(a.inMiddle, func(now, was bool) {
				if now != was && in.Focused() && in.Composing() {
					list.Focus(ui.FocusOptions{PreventScroll: true})
					in.Focus(ui.FocusOptions{PreventScroll: true})
				}
			})
			room := a.newRoom()
			in.Style(s.MaxHeight(func() float32 { return max(48, room()-56) }), s.PaddingY(8))
			if ui.Untrack(keyboardOver()) || f.query.Peek() != "" {
				in.AutoFocus()
			}
		}
		in.OnPress(func(down bool) {
			if !down {
				in.Focus()
			}
		})
		machines := ui.NewMemoFunc(func() []string {
			a.on()
			var out []string
			for _, m := range a.snap.Machines {
				if m.Up() && (f.card == nil || f.card.Machine == m.Name) {
					out = append(out, m.Name)
				}
			}
			return out
		}, slices.Equal)
		list.Children(func() {
			ui.For(machines, func(m string) string { return m }, a.machineFolders)
		})
	})
}

func (a *App) machineFolders(machine string) {
	f := a.form
	found := ui.NewMemoFunc(func() []place {
		a.on()
		m := a.machineOf(machine)
		if m == nil {
			return nil
		}
		q := strings.TrimSpace(f.query.Get())
		var out []place
		for _, dir := range a.foldersOn(*m) {
			if strings.Contains(strings.ToLower(dir), strings.ToLower(q)) || strings.HasPrefix(tilde(dir), q) {
				out = append(out, place{machine, dir})
			}
		}
		typed := place{machine, path.Clean(q)}
		known := func(p place) bool { return p == typed || tilde(p.Folder) == typed.Folder }
		if (path.IsAbs(q) || q == "~" || strings.HasPrefix(q, "~/")) && !slices.ContainsFunc(out, known) {
			out = append([]place{typed}, out...)
		}
		return out
	}, slices.Equal)
	known := func() []string {
		a.on()
		if m := a.machineOf(machine); m != nil {
			return a.foldersOn(*m)
		}
		return nil
	}
	section(machine, "")
	now := ui.NewMemo(func() place { a.on(); return a.placeOf() })
	ui.For(found, func(p place) place { return p }, func(p place) {
		name, words := path.Base(p.Folder), tilde(p.Folder)
		if !slices.Contains(ui.Untrack(known), p.Folder) {
			name, words = "Use "+words, ""
		}
		choiceRow("folder", fixed(name), fixed(words), func() bool { return now.Get() == p }, func() { a.choosePlace(p) })
	})
	choiceRow("folder", fixed("All folders on "+machine), fixed(""), nil, func() { a.browseTo(place{Machine: machine}) })
}

// browsePage shows the folders in one folder of a machine.
func (a *App) browsePage() {
	f := a.form
	at := ui.NewMemoFunc(func() folderList { a.on(); return f.browse }, func(x, y folderList) bool {
		return x.place == y.place && x.parent == y.parent && x.loading == y.loading && x.why == y.why && slices.Equal(x.names, y.names)
	})
	a.eachLink(at.Peek().Machine, func() {
		if b := at.Peek(); b.why != "" {
			a.browseTo(b.place)
		}
	})
	column(s.Gap(12)).Children(func() {
		pathLine(func() string {
			b := at.Get()
			if b.Folder == "" {
				return b.Machine
			}
			return b.Machine + " · " + tilde(b.Folder)
		}, font.Line, tone.Text2).TruncateMiddle()
		button(func() string {
			if b := at.Get(); b.Folder != "" {
				return "Use " + path.Base(b.Folder)
			}
			return "Use this folder"
		}, lookMain, func() { a.choosePlace(at.Peek().place) }).Disabled(func() bool { return at.Get().Folder == "" })
	})
	column().Children(func() {
		choiceRow("arrow-left", func() string {
			if at.Get().parent == "" || at.Get().Folder == at.Get().home {
				return "All machines"
			}
			return "Folder above"
		}, fixed(""), func() bool { return false }, func() {
			b := at.Peek()
			if b.parent == "" || b.Folder == b.home {
				a.change(func() { f.browse = folderList{} })
				return
			}
			a.browseTo(place{b.Machine, b.parent})
		})
		hairline(0)
		ui.Show(func() bool { b := at.Get(); return b.why != "" || b.loading || len(b.names) == 0 }, func() {
			txt(func() string {
				switch b := at.Get(); {
				case b.why != "":
					return b.why
				case b.loading:
					return "Reading the folder"
				}
				return "No folders in here."
			}, font.Body, tone.Text2).Style(s.PaddingY(16))
		})
		names := ui.NewMemoFunc(func() []string { return at.Get().names }, slices.Equal)
		ui.For(names, func(n string) string { return n }, func(n string) {
			choiceRow("folder", fixed(n), fixed(""), nil, func() {
				b := at.Peek()
				a.browseTo(place{b.Machine, path.Join(b.Folder, n)})
			})
		})
	})
}

// firstLines shows what happened to a new agent before its first answer.
func (a *App) firstLines(r Route) {
	steps := ui.NewMemoFunc(func() []step { a.on(); return a.firstSteps(r) }, slices.Equal)
	ui.Show(func() bool { return len(steps.Get()) > 0 }, func() {
		column(s.Gap(14), s.PaddingY(12)).Children(func() {
			ui.For(steps, func(x step) string { return x.words }, func(x step) {
				row(s.Gap(12), s.Align(s.Start)).Children(func() {
					ui.Box().Style(s.Size(s.Px(20)), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						if x.done {
							Icon("check", 18, tone.Text2)
							return
						}
						ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(tone.Work))
					})
					color := tone.Text
					if x.done {
						color = tone.Text2
					}
					txt(x.words, font.Line, color).Style(s.Grow(1), s.Basis(0))
					txt(x.took, font.Small, tone.Text3).Style(s.NoWrap(true))
				})
			})
		})
	})
}

// tryAgain is a button that connects to every machine again.
func (a *App) tryAgain(l look) {
	button("Try again", l, func() {
		for _, m := range a.snap.Machines {
			a.B.Retry(m.Name)
		}
	})
}
