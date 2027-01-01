package newtask

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Width is the width of the form, in DIPs.
const Width = 600

var (
	label   = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	field   = s.Of(s.Gap(6))
	areaBox = s.Of(s.Padding(8, 12), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1.5), s.BorderColor(theme.Line2), s.Gap(6))
	area    = s.Of(s.MinHeight(88), s.MaxHeight(200), s.FontSize(14), s.LineHeight(1.5), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3))
	chipRow = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Wrap(true), s.Align(s.Center))
	chip    = s.Of(s.Height(28), s.Padding(0, 12), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.FontSize(12.5), s.FontWeight(s.Medium),
		s.BorderWidth(1), s.Cursor(s.CursorPointer), s.SingleLine(true), s.MaxWidth(260), s.Focused(s.BorderColor(s.Palette.Accent)))
	picture = s.Of(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 4, 0, 10), s.Gap(4), s.Radius(6), s.Align(s.Center), s.Background(theme.Fill2), s.FontSize(12), s.TextColor(theme.Text2))
	drop    = s.Of(s.Width(18), s.Height(18), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.FontSize(11), s.TextColor(theme.Text3), s.Cursor(s.CursorPointer))
	small   = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true))
)

func (sh *Sheet) label(f int, text string) {
	ui.Text(text).Style(label, s.TextColor(func() s.Color {
		if f != 0 && sh.NoticeAt.Get() == f && sh.Notice.Get() != "" {
			return theme.AccentText()
		}
		return theme.Text2()
	}))
}

// View makes the form. Call it once in the window's view.
func (sh *Sheet) View() {
	dialog.Show(sh.Open, dialog.Frame{
		Icon: dialog.IconPlus, Title: "New task", Cancel: "Keep and close", Width: Width, FocusBody: true,
		Second:  &dialog.Button{Label: "Add and start", Keys: dialog.SendKeys(), Keep: true, Run: func() { sh.File(true) }},
		Primary: &dialog.Button{Label: "Add", Keep: true, Run: func() { sh.File(false) }},
	}, sh.body)
}

func (sh *Sheet) body() {
	ui.Column().Style(field).Children(func() {
		sh.label(FieldTask, "Task")
		ui.Column().Style(areaBox, s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
			ta := ui.TextAreaBase(sh.Task).Placeholder("What is the task? The first line is its title.")
			ta.OnPaste(sh.Paste)
			ta.OnChange(func() { sh.Notice.Set("") })
			ta.Style(area).Label("Task").FocusRing(false).AutoFocus()
			ta.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Key != ui.KeyEnter {
					return false
				}
				switch ev.Mods {
				case 0:
					sh.File(false)
				case ui.Ctrl, ui.Cmd:
					sh.File(true)
				default:
					return false
				}
				return true
			})
			ui.Show(func() bool { return len(sh.Images.Get()) > 0 }, func() {
				ui.Dynamic(func() {
					images := sh.Images.Get()
					ui.Row().Style(chipRow).Children(func() {
						for i, im := range images {
							ui.Row().Style(picture).Children(func() {
								ui.Text(im.Name).Style(s.SingleLine(true))
								ui.Row().Style(drop, theme.ButtonHover()).Role(ui.RoleButton).Focusable().Label("Remove " + im.Name).
									OnClick(func() { sh.DropImage(i) }).Children(func() { ui.Text("✕") })
							})
						}
					})
				})
			})
			ui.Text("⇧↵  new line").Style(small)
		})
	})
	ui.Dynamic(func() { sh.choices(sh.Found.Get()) })
	ui.Show(func() bool { return sh.Notice.Get() != "" }, func() {
		ui.Dynamic(func() { dialog.Warn(sh.Notice.Get()) })
	})
}

func (sh *Sheet) choices(r Read) {
	ui.Column().Style(field).Children(func() {
		sh.label(0, "Project")
		ui.Row().Style(chipRow).Children(func() {
			if r.Project == "" {
				ui.Text(func() string {
					if sh.Reading.Get() {
						return "Looking"
					}
					return "None. The card stays in this session."
				}).Style(small)
				return
			}
			pick(sh.NoProject, 0, ProjectLabel(r.Project))
			pick(sh.NoProject, 1, "None, this session")
		})
	})
	ui.Column().Style(field).Children(func() {
		sh.label(0, "Stage")
		ui.Row().Style(chipRow).Children(func() {
			pick(sh.Stage, 0, "Todo")
			pick(sh.Stage, 1, "Plan first")
		})
	})
	ui.Column().Style(field).Children(func() {
		sh.label(FieldAgent, "Agent to start")
		ui.Row().Style(chipRow).Children(func() {
			for i, a := range r.Agents {
				pick(sh.Agent, i, a.Cmd)
			}
			if len(r.Agents) == 0 {
				ui.Text(func() string {
					switch {
					case sh.Reading.Get():
						return "Looking"
					case r.Err != nil:
						return "Not known"
					}
					return "None is installed"
				}).Style(small)
			}
		})
	})
	machines := sh.Machines.Peek()
	if len(machines) == 0 {
		return
	}
	ui.Column().Style(field).Children(func() {
		sh.label(FieldMachine, "Machine")
		ui.Row().Style(chipRow).Children(func() {
			for i, m := range machines {
				pick(sh.Machine, i, MachineLabel(m))
			}
		})
	})
}

func pick(sel *ui.Signal[int], i int, text string) {
	on := func() bool { return sel.Get() == i }
	choose := func(from, to func() s.Color) func() s.Color {
		return func() s.Color {
			if on() {
				return to()
			}
			return from()
		}
	}
	ui.Row().Style(chip, s.Background(choose(theme.Fill, theme.AccentSoft)), s.BorderColor(choose(theme.Line, theme.Accent)),
		s.TextColor(choose(theme.Text, theme.AccentText))).Focusable().Role(ui.RoleRadio).Label(strings.TrimSpace(text)).
		AccessSelected(on).OnClick(func() { sel.Set(i) }).
		Children(func() { ui.Text(text).Style(s.SingleLine(true), s.Ellipsis("…")) })
}
