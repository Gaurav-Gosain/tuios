package phone

import (
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// setting is a signal that follows one of the settings and keeps what the
// person chooses.
func setting[T comparable](a *App, get func(Settings) T, set func(*Settings, T)) *ui.Signal[T] {
	v := ui.NewSignal(get(a.Settings()))
	ui.Watch(func() T {
		a.on()
		return get(a.Settings())
	}, func(now, _ T) { v.Set(now) })
	ui.Watch(v.Get, func(now, _ T) {
		if get(a.Settings()) != now {
			a.setSettings(func(all *Settings) { set(all, now) })
			a.feel(FeelStep)
		}
	})
	return v
}

func (a *App) settings() {
	a.sub(fixed("Settings"), func() {
		a.columns(func() {
			section("Look", "")
			card(func() {
				column(s.Padding(14, 18, 18, 18), s.Gap(14)).Children(func() {
					txt("Home", font.Name, tone.Text)
					homeViewChoice(a.homeNow, a.SetHome)
				})
				hairline(18)
				choose("Appearance", "", setting(a, func(x Settings) int { return int(x.Appearance) }, func(x *Settings, v int) { x.Appearance = Appearance(v) }), "System", "Dark", "Light")
				hairline(18)
				choose("Colors", "", setting(a, func(x Settings) int {
					if x.Grey {
						return 1
					}
					return 0
				}, func(x *Settings, v int) { x.Grey = v == 1 }), "tuios", "Grey")
			})
			section("Terminal", "")
			card(func() {
				toggle("Fit terminals to this device", "A terminal takes the size of this device while you use it here. Another device gets its size back when you use it there.",
					setting(a, func(x Settings) bool { return x.FitPanes }, func(x *Settings, v bool) { x.FitPanes = v }))
				hairline(18)
				choose("Key bar", "When needed: the key bar hides while a keyboard is connected.",
					setting(a, func(x Settings) int { return int(x.KeyBar) }, func(x *Settings, v int) { x.KeyBar = KeyBarMode(v) }), "When needed", "Always")
				hairline(18)
				a.keyOrder()
				item{Icon: "command", Name: fixed("Keyboard shortcuts"), Line: a.shortcutWord, Tap: a.goTo(routeShortcuts, "Keyboard shortcuts")}.show()
			})
		}, func() {
			section("This device", "")
			card(func() {
				item{Icon: "bell", Name: fixed("Notifications"), Value: a.notifyWord, First: true, Tap: a.goTo(routeNotifications, "Notifications")}.show()
				if a.Hooks.LiveCard {
					item{Icon: "bot", Name: fixed("Live card"), Value: a.cardLookName, Tap: a.goTo(routeLiveCard, "Live card")}.show()
				}
				if a.Hooks.Feel != nil {
					hairline(18)
					toggle("Haptics", "The device taps your hand when you change a tab or a switch, and when an action ends.",
						setting(a, func(x Settings) bool { return !x.NoHaptics }, func(x *Settings, v bool) { x.NoHaptics = !v }))
				}
				hairline(18)
				column(s.Padding(14, 18, 18, 18), s.Gap(4)).Children(func() {
					txt("Key of this device", font.Name, tone.Text)
					txt("A machine lets this device in by this key. The key is not a secret.", font.Line, tone.Text2)
					column(s.PaddingTop(8)).Children(func() { a.codeBox(a.B.PublicKey(), a.B.PublicKey()) })
				})
			})
			if a.Hooks.Version != "" {
				section("About", "")
				card(func() { fact("Version", fixed(a.Hooks.Version), nil) })
			}
		})
	})
}

func (a *App) notifications() {
	c := ui.Current()
	group := func(at func(*Settings) *bool) *ui.Signal[bool] {
		return setting(a, func(x Settings) bool { return *at(&x) && !a.unasked(x) }, func(x *Settings, v bool) { *at(x) = v })
	}
	answer := group(func(x *Settings) *bool { return &x.Notifications })
	finished := group(func(x *Settings) *bool { return &x.NotifyFinished })
	problems := group(func(x *Settings) *bool { return &x.NotifyProblems })
	on := func() bool { return answer.Get() || finished.Get() || problems.Get() }
	closed := setting(a, func(x Settings) bool { return x.PushClosed }, func(x *Settings, v bool) { x.PushClosed = v })
	ui.Watch(func() bool { return on() || closed.Get() }, func(now, _ bool) {
		if now {
			c.Post(a.askNotify)
		}
	})
	blocked := func() bool {
		a.on()
		set := a.Settings()
		return set.Notifies() && set.NotifyAsked && a.Hooks.NotifyBlocked != nil && a.Hooks.NotifyBlocked()
	}
	a.sub(fixed("Notifications"), func() {
		column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center)).Children(func() {
			ui.Show(blocked, func() {
				column(cardStyle, s.MarginTop(16), s.Padding(18), s.Gap(14)).Role(ui.RoleStatus).Children(func() {
					column(s.Gap(4)).Children(func() {
						txt("This device blocks notifications from tuios", font.Name, tone.Text)
						txt("Allow them in the settings of the device.", font.Line, tone.Text2)
					})
					if a.Hooks.NotifySettings != nil {
						button("Open the device settings", lookMain, a.Hooks.NotifySettings)
					}
				})
			})
			column(cardStyle, s.MarginTop(16)).Children(func() {
				toggle("An agent needs your answer", "It stands still until you answer: a request, a plan or a question.", answer)
				hairline(18)
				toggle("An agent you talk to finished", "Only when its last message came from you.", finished)
				hairline(18)
				toggle("Problems", "An agent stopped with an error, or a machine has trouble.", problems)
				if a.Hooks.PushStatus == nil {
					return
				}
				hairline(18)
				toggle("Also while the app is closed", "Each machine sends the questions through a UnifiedPush app, such as ntfy. Only this device can read them.", closed).Disabled(func() bool { return !answer.Get() })
				status := func() string {
					a.on()
					if !answer.Get() || !closed.Get() || blocked() {
						return ""
					}
					return a.Hooks.PushStatus()
				}
				ui.Show(func() bool { return status() != "" }, func() {
					txt(status, font.Line, tone.Text2).Role(ui.RoleStatus).Style(s.Padding(0, 18, 16, 18))
				})
			})
			txt("Mail between agents and notices never send a notification.", font.Line, tone.Text2).Style(s.Padding(10, 18, 0, 18))
			a.mutedList()
			a.lockCards(on)
		})
	})
}

// shortcuts are the shortcuts of a keyboard in the order of the page, by the
// ids of appui.DefaultChords.
var shortcuts = []struct {
	group string
	items [][2]string
}{
	{"Go to", [][2]string{
		{"next_window", "Next terminal"}, {"prev_window", "Previous terminal"},
		{"next_session", "Next session"}, {"prev_session", "Previous session"},
		{"prefix_next_attention", "Next question"}, {"gui_inbox", "Home"}, {"open_settings", "Settings"},
	}},
	{"In a terminal", [][2]string{
		{"gui_copy", "Copy"}, {"gui_paste", "Paste"}, {"gui_toggle_keybar", "Show or hide the key bar"},
		{"gui_font_bigger", "Larger text"}, {"gui_font_smaller", "Smaller text"}, {"gui_font_reset", "Normal text size"},
	}},
}

func (a *App) shortcutWord() string {
	a.on()
	off := a.Settings().DisabledShortcuts
	n := 0
	for _, g := range shortcuts {
		for _, it := range g.items {
			for _, k := range appui.DefaultChords[it[0]] {
				if off[k] {
					n++
				}
			}
		}
	}
	if n == 0 {
		return "All on"
	}
	return strconv.Itoa(n) + " off"
}

func (a *App) shortcutsPage() {
	a.sub(fixed("Keyboard shortcuts"), func() {
		txt("Turn a shortcut off to send its keys to the terminal.", font.Line, tone.Text2).Style(s.PaddingTop(8))
		group := func(at int) func() {
			return func() {
				section(shortcuts[at].group, "")
				card(func() {
					first := true
					for _, it := range shortcuts[at].items {
						for _, k := range appui.DefaultChords[it[0]] {
							if !first {
								hairline(18)
							}
							first = false
							toggle(it[1], chordWords(k), setting(a, func(x Settings) bool { return !x.DisabledShortcuts[k] }, func(x *Settings, v bool) { x.setShortcut(k, v) }))
						}
					}
				})
			}
		}
		a.columns(group(0), group(1))
	})
}

// setShortcut turns a shortcut on or off. The map of the settings before stays
// as it is, because another goroutine may read it.
func (x *Settings) setShortcut(chord string, on bool) {
	off := make(map[string]bool, len(x.DisabledShortcuts)+1)
	for k, v := range x.DisabledShortcuts {
		off[k] = v
	}
	if on {
		delete(off, chord)
	} else {
		off[chord] = true
	}
	x.DisabledShortcuts = off
}

// chordWords writes a chord as a keyboard shows it: Ctrl + Shift + C.
func chordWords(chord string) string {
	parts := strings.Split(chord, "+")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " + ")
}

// choose is a setting with a few choices beside each other, or under each other
// when the text is large and the screen narrow.
func choose(label, note string, v *ui.Signal[int], options ...string) {
	size, scale := ui.Current().Size(), textScale()
	under := func() bool { return len(options) > 2 && scale() >= largeText && size.Get().Width < 600 }
	column(s.Padding(14, 18, 18, 18), s.Gap(12)).Children(func() {
		column(s.Gap(2)).Children(func() {
			txt(label, font.Name, tone.Text)
			if note != "" {
				txt(note, font.Line, tone.Text2)
			}
		})
		parts := ui.SegmentedBase(v)
		parts.Group.Label(label).Style(s.Align(s.Stretch), s.MinHeight(48), s.Radius(24), s.Background(tone.Fill), s.Direction(func() s.Axis {
			if under() {
				return s.Vertical
			}
			return s.Horizontal
		})).Children(func() {
			for i, o := range options {
				on := func() bool { return v.Get() == i }
				parts.Segment().Label(o).Style(s.Dynamic(func() s.Attr {
					if under() {
						return s.Of(s.NoShrink(true))
					}
					return s.Of(s.Grow(1), s.Basis(0))
				}), s.MinWidth(0), s.MinHeight(48), s.Padding(4), s.Align(s.Stretch), s.Justify(s.Center), s.Pressed(s.Opacity(0.7))).Children(func() {
					row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Center), s.Radius(20), s.Padding(8, 6), s.Background(func() s.Color {
						if on() {
							return tone.Sel
						}
						return s.Transparent
					})).Children(func() {
						txt(o, font.Line, tone.Text2).Style(s.TextAlign(s.Center), s.FontWeight(500), s.TextColor(func() s.Color {
							if on() {
								return tone.Text
							}
							return tone.Text2
						}))
					})
				})
			}
		})
	})
}

// toggle is a setting that is on or off. The whole row is the switch.
func toggle(label, note string, v *ui.Signal[bool]) ui.Element {
	return ui.SwitchBase(v).Label(label+", "+note).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(16), s.Padding(14, 18), s.MinHeight(56), s.NoShrink(true), pressStyle, dimStyle).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			txt(label, font.Name, tone.Text)
			txt(note, font.Line, tone.Text2)
		})
		at := ui.AnimateTo(func() float32 {
			if v.Get() {
				return 20
			}
			return 0
		}, overSpring)
		ui.Box().Style(s.Width(48), s.Height(28), s.NoShrink(true), s.Radius(14), ui.Animate(colorMove), s.Background(func() s.Color {
			if v.Get() {
				return tone.Ok
			}
			return tone.Fill2
		})).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Left(3), ui.LivePose(ui.AnimatedPose{X: at}), s.Size(s.Px(22)), s.Radius(11), s.Background(tone.White))
		})
	})
}
