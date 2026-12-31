package spawn

import (
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Width is the dialog's width, in DIPs.
const Width = 600

var (
	label   = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	field   = s.Of(s.Gap(6))
	areaBox = s.Of(s.Padding(8, 12), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1.5), s.BorderColor(theme.Line2), s.Gap(6))
	area    = s.Of(s.MinHeight(66), s.MaxHeight(176), s.FontSize(14), s.LineHeight(1.5), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3))
	chipRow = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Wrap(true))
	chip    = s.Of(s.Height(28), s.Padding(0, 12), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.FontSize(12.5), s.FontWeight(s.Medium),
		s.BorderWidth(1), s.Cursor(s.CursorPointer), s.Focused(s.BorderColor(s.Palette.Accent)))
	inline   = s.Of(s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center))
	short    = s.Of(s.Width(260), s.Height(34), s.FontSize(13))
	noteText = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true))
)

func shortDir(dir string) string {
	if home := proto.Home(); home != "" {
		if dir == home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(dir, home+"/"); ok {
			return "~/" + rest
		}
	}
	return dir
}

func (sh *Sheet) shown(all bool) []Agent {
	agents := sh.Info.Get().Agents
	if all {
		return agents
	}
	pick := sh.Agent.Get()
	var out []Agent
	for i, a := range agents {
		if a.Installed || i == pick {
			out = append(out, a)
		}
	}
	return out
}

func (sh *Sheet) label(f int, text string) {
	ui.Text(text).Style(label, s.TextColor(func() s.Color {
		if sh.NoticeAt.Get() == f && sh.Notice.Get() != "" {
			return theme.AccentText()
		}
		return theme.Text2()
	}))
}

// View makes the dialog. Call it once in the window's view.
func (sh *Sheet) View() {
	ui.Dynamic(func() {
		if !sh.Open.Get() {
			return
		}
		f := dialog.Frame{
			Icon: dialog.IconPlus, Title: locales.SpawnTitle(), Subtitle: locales.SpawnIn(shortDir(sh.folder)),
			Cancel: locales.CommonCancel(), Width: Width, FocusBody: true,
			Primary: &dialog.Button{Label: locales.SpawnStartOne(), Keep: true, Run: func() { sh.Start() }},
		}
		dialog.Show(sh.Open, f, sh.body)
	})
}

func (sh *Sheet) body() {
	where, more := ui.NewSignal(sh.Where.Peek()), ui.NewSignal(false)
	ui.Watch(where.Get, func(w, _ int) { sh.SetWhere(w) })
	ui.Watch(sh.Where.Get, func(w, _ int) { where.Set(w) })
	ui.Column().Style(field).Children(func() {
		sh.label(FieldTask, locales.SpawnTask())
		ui.Column().Style(areaBox, s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
			ta := ui.TextAreaBase(sh.Task).Placeholder(locales.SpawnTaskPlaceholder())
			ta.Style(area).Label(locales.SpawnTask()).FocusRing(false).AutoFocus()
			ta.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Key == ui.KeyEnter && (ev.Mods == 0 || ev.Mods == ui.Cmd) {
					sh.Start()
					return true
				}
				return false
			})
			ta.OnChange(sh.FollowTask)
			ui.Text("⇧↵  " + locales.CockpitHintNewLine()).Style(noteText)
		})
	})
	ui.Column().Style(field).Children(func() {
		sh.label(FieldAgent, locales.SpawnAgent())
		ui.Row().Style(chipRow).Children(func() {
			ui.For(func() []Agent { return sh.shown(more.Get()) }, func(a Agent) string { return a.ID }, func(a Agent) {
				i := func() int { return slices.IndexFunc(sh.Info.Get().Agents, func(x Agent) bool { return x.ID == a.ID }) }
				on := func() bool { return sh.Agent.Get() == i() }
				el := ui.Row().Style(chip,
					s.Background(func() s.Color {
						if on() {
							return theme.AccentSoft()
						}
						return theme.Fill()
					}),
					s.BorderColor(func() s.Color {
						if on() {
							return theme.Accent()
						}
						return theme.Line()
					}),
					s.TextColor(func() s.Color {
						switch {
						case on():
							return theme.AccentText()
						case !a.Installed:
							return theme.Text4()
						}
						return theme.Text()
					})).Focusable().Role(ui.RoleRadio).Label(a.Cmd).AccessSelected(on)
				el.OnClick(func() {
					sh.Agent.Set(max(slices.IndexFunc(sh.Info.Peek().Agents, func(x Agent) bool { return x.ID == a.ID }), 0))
					sh.Notice.Set("")
				})
				el.Children(func() { ui.Text(a.Cmd) })
				if !a.Installed {
					el.Tooltip(locales.SpawnAgentMissing())
				}
			})
			ui.Show(func() bool { return !more.Get() && len(sh.shown(false)) < len(sh.Info.Get().Agents) }, func() {
				ui.Row().Style(chip, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text3)).
					Focusable().Role(ui.RoleButton).Label(locales.SpawnMoreAgents()).
					OnClick(func() { more.Set(true) }).
					Children(func() { ui.Text(locales.SpawnMoreAgents()) })
			})
			ui.Show(func() bool { return sh.Reading.Get() }, func() { ui.Text(locales.SpawnReading()).Style(noteText) })
		})
	})
	ui.Column().Style(field).Children(func() {
		sh.label(FieldModel, locales.SpawnModel())
		ui.Row().Style(inline).Children(func() {
			dialog.Input(sh.Model, locales.SpawnModelDefault(), false).Style(short).Label(locales.SpawnModel())
			ui.Show(func() bool { return strings.TrimSpace(sh.Model.Get()) != "" }, func() { ui.Text(locales.SpawnModelPassed()).Style(noteText) })
		})
	})
	ui.Column().Style(field).Children(func() {
		sh.label(FieldWhere, locales.SpawnWhere())
		ui.Row().Style(inline).Children(func() {
			ui.Segmented(where, locales.SpawnThisFolder(), locales.SpawnNewWorktree()).Label(locales.SpawnWhere())
			ui.Text(func() string {
				in := sh.Info.Get()
				if in.Repo == "" || in.Head == "" {
					return ""
				}
				return locales.SpawnFromBranch(in.Repo, in.Head)
			}).Style(noteText)
		})
	})
	ui.Show(func() bool { return sh.Where.Get() == InWorktree }, func() {
		ui.Column().Style(field).Children(func() {
			sh.label(FieldBranch, locales.SpawnBranch())
			ui.Row().Style(inline).Children(func() {
				dialog.Input(sh.Branch, "agent/name", false).Style(short).Label(locales.SpawnBranch())
				ui.Show(sh.AutoBranch, func() { ui.Text(locales.SpawnFromTask()).Style(noteText) })
			})
		})
		ui.Column().Style(field).Children(func() {
			sh.label(FieldBase, locales.SpawnBase())
			ui.Row().Style(inline).Children(func() {
				dialog.Input(sh.Base, "HEAD", false).Style(short).Label(locales.SpawnBase())
				ui.Show(func() bool { return sh.Info.Get().Dirty > 0 }, func() {
					ui.Text(func() string { return locales.SpawnDirty(sh.Info.Get().Dirty) }).Style(noteText)
				})
			})
		})
		ui.Column().Style(field).Children(func() {
			sh.label(FieldAttempts, locales.SpawnAttempts())
			ui.Row().Style(inline).Children(func() {
				ui.Stepper(sh.Attempts, 1, MaxAttempts, 1).Label(locales.SpawnAttempts())
				ui.Text(func() string {
					if n := int(sh.Attempts.Get()); n > 1 {
						return locales.SpawnManyAttempts(n)
					}
					return locales.SpawnOneAttempt()
				}).Style(s.FontSize(13), s.TextColor(theme.Text2))
			})
		})
	})
	ui.Show(func() bool { return sh.Notice.Get() != "" }, func() {
		ui.Dynamic(func() { dialog.Warn(sh.Notice.Get()) })
	})
}
