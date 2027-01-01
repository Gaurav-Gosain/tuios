package phone

import (
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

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
	ready := entryReady()
	a.sub(fixed("Settings"), func() {
		a.columns(func() {
			section("Features", "")
			card(func() {
				toggle("Only terminals", "Show terminals and files only.", setting(a, func(x Settings) bool { return x.OnlyTerminals }, func(x *Settings, v bool) { x.OnlyTerminals = v }))
			})
			section("Look", "")
			card(func() {
				choose("Appearance", "", setting(a, func(x Settings) int { return int(x.Appearance) }, func(x *Settings, v int) { x.Appearance = Appearance(v) }), "System", "Dark", "Light")
				hairline(16)
				choose("Colors", "", setting(a, func(x Settings) int {
					if x.Grey {
						return 1
					}
					return 0
				}, func(x *Settings, v int) { x.Grey = v == 1 }), "tuios", "Gray")
				if !a.terminalsOnly() {
					hairline(16)
					column(s.Padding(16, 8, 8, 8), s.Gap(8)).Children(func() {
						txt("Home", font.Name, tone.Text).Style(s.PaddingX(8))
						a.homeOptions()
					})
				}
			})
		}, func() { ui.Show(ready, func() { a.terminalSettings(); a.deviceSettings() }) })
	})
}

func (a *App) terminalSettings() {
	section("Terminal", "")
	card(func() {
		toggle("Fit terminals to this device", "Resize the terminal to fit this screen.",
			setting(a, func(x Settings) bool { return x.FitPanes }, func(x *Settings, v bool) { x.FitPanes = v }))
		hairline(16)
		choose("Key bar", "Select Always to keep the bar visible with a keyboard.",
			setting(a, func(x Settings) int { return int(x.KeyBar) }, func(x *Settings, v int) { x.KeyBar = KeyBarMode(v) }), "When needed", "Always")
		hairline(16)
		a.keyOrder()
		item{Icon: "command", Name: fixed("Keyboard shortcuts"), Line: a.shortcutWord, Tap: a.goTo(routeShortcuts, "Keyboard shortcuts")}.show()
	})
}

func (a *App) deviceSettings() {
	if !a.terminalsOnly() && a.Hooks.Speech != nil {
		section("Dictation", "")
		card(func() {
			a.voiceChoices()
			toggle("Spoken line breaks", "Say “new line” in English to start a line.", setting(a, func(x Settings) bool { return x.SpokenLines }, func(x *Settings, v bool) { x.SpokenLines = v }))
			toggle("Show the read aloud button", "Tap Play below an answer to hear it.", setting(a, func(x Settings) bool { return x.ReadAnswers }, func(x *Settings, v bool) { x.ReadAnswers = v }))
			button("Speech options", lookPlain, a.voiceOptions)
			a.speechLicenses()
		})
	}
	section("This device", "")
	card(func() {
		if !a.terminalsOnly() {
			item{Icon: "bell", Name: fixed("Notifications"), Value: a.notifyWord, First: true, Tap: a.goTo(routeNotifications, "Notifications")}.show()
			if a.Hooks.LiveCard {
				item{Icon: "bot", Name: fixed("Live card"), Value: a.cardLookName, Tap: a.goTo(routeLiveCard, "Live card")}.show()
			}
			if a.Hooks.KeepOn != nil {
				hairline(16)
				toggle("Keep the screen on while an agent works", "This applies to the conversation or terminal for two minutes after your last touch. A low battery cancels it.",
					setting(a, func(x Settings) bool { return !x.NoAwake }, func(x *Settings, v bool) { x.NoAwake = !v }))
			}
		}
		if a.Hooks.Feel != nil {
			if !a.terminalsOnly() {
				hairline(16)
			}
			toggle("Haptics", "Feel a tap when you change tabs, use a switch or finish an action.",
				setting(a, func(x Settings) bool { return !x.NoHaptics }, func(x *Settings, v bool) { x.NoHaptics = !v }))
		}
		if !a.terminalsOnly() || a.Hooks.Feel != nil {
			hairline(16)
		}
		column(s.Padding(16), s.Gap(4)).Children(func() {
			txt("Key of this device", font.Name, tone.Text)
			txt("Machines use this public key to identify this device.", font.Line, tone.Text2)
			column(s.PaddingTop(8)).Children(func() { a.codeBox(a.B.PublicKey(), a.B.PublicKey()) })
		})
	})
	if a.Hooks.Version != "" {
		section("About", "")
		card(func() { fact("Version", fixed(a.Hooks.Version), nil) })
	}
}

func (a *App) homeOptions() {
	options := column(s.Gap(4))
	room := func() bool { return options.Size().Get().Width >= 216*a.scale() }
	options.Children(func() {
		for _, v := range homeViews {
			on := func() bool { return a.homeNow() == v.id }
			tap(v.name+", "+v.words, func() { a.SetHome(v.id) }).AccessSelected(on).Style(s.Radius(12), s.Padding(8), s.Background(func() s.Color {
				if on() {
					return tone.Accent.Alpha(0.09)
				}
				return s.Transparent
			}), s.Gap(12), s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
				row(s.Gap(12), s.Align(s.Start), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					row(s.Size(s.Px(20)), s.NoShrink(true), s.MarginTop(2), s.Justify(s.Center), s.Radius(10), s.BorderWidth(1.5), s.BorderColor(func() s.Color {
						if on() {
							return tone.Accent
						}
						return tone.Text3
					}), s.Background(func() s.Color {
						if on() {
							return tone.PrimBg
						}
						return s.Transparent
					})).Children(func() {
						ui.Show(on, func() { Icon("check", 14, tone.PrimFg).Style(s.Size(s.Px(14))) })
					})
					column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
						txt(v.name, font.Name, tone.Text)
						txt(v.words, font.Small, tone.Text2)
					})
				})
				ui.Show(room, func() { homeSample(v.id) })
			})
		}
	})
}

func homeSample(id string) {
	box := column(s.NoShrink(true), s.Width(80), s.Height(60), s.Radius(8), s.Background(tone.Ground), s.BorderWidth(1), s.BorderColor(tone.Line2), s.Padding(6), s.Gap(4))
	box.Children(func() {
		picBar(46, 4, tone.Text)
		switch id {
		case viewNeedsYou:
			column(s.Gap(4), s.Radius(4), s.Padding(4), s.Background(tone.Raised)).Children(func() {
				picAgent(tone.Need, 70)
				row(s.Gap(4)).Children(func() { picPill(tone.Fill2); picPill(tone.PrimBg) })
			})
			picAgent(tone.Work, 60)
		case viewAsk:
			picAgent(tone.Need, 65)
			picAgent(tone.Work, 50)
			row(s.Gap(4), s.Padding(4), s.Radius(4), s.Background(tone.Raised)).Children(func() {
				row(s.Grow(1)).Children(func() { picBar(72, 4, tone.Text3) })
				ui.Box().Style(s.Size(s.Px(10)), s.Radius(5), s.Background(tone.PrimBg))
			})
		case viewProjects:
			for _, state := range []s.Color{tone.Need, tone.Work} {
				column(s.Gap(3), s.Radius(4), s.Padding(2, 4), s.Background(tone.Raised)).Children(func() {
					picBar(36, 3, tone.Text)
					picAgent(state, 70)
				})
			}
		}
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
				column(cardStyle, s.MarginTop(16), s.Padding(16), s.Gap(12)).Role(ui.RoleStatus).Children(func() {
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
				brief := func() bool { return a.scale() >= largeText && !a.wide() }
				toggleNote("An agent needs your answer", "For requests, plans and questions.", answer, brief)
				if a.Hooks.PushStatus != nil {
					hairline(16)
					const detail = "Use a UnifiedPush app such as ntfy. Only this device can read the questions."
					toggleNote("Also while the app is closed", detail, closed, brief).Disabled(func() bool { return !answer.Get() })
					ui.Show(brief, func() { txt(detail, font.Small, tone.Text2).Style(s.Padding(0, 16, 16, 16)) })
					status := func() string {
						a.on()
						if !answer.Get() || !closed.Get() || blocked() {
							return ""
						}
						return a.Hooks.PushStatus()
					}
					ui.Show(func() bool { return status() != "" }, func() {
						txt(status, font.Line, tone.Text2).Role(ui.RoleStatus).Style(s.Padding(0, 16, 16, 16))
					})
				}
				hairline(16)
				toggle("An agent you talk to finished", "Only when its last message came from you.", finished)
				hairline(16)
				toggle("Problems", "An agent stops with an error or a machine has a problem.", problems)
			})
			txt("You get no notifications for notices or mail between agents.", font.Line, tone.Text2).Style(s.Padding(12, 16, 0, 16))
			a.mutedList()
			a.lockCards(on)
		})
	})
}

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
		{"gui_find", "Find in pane"}, {"gui_copy", "Copy"}, {"gui_paste", "Paste"}, {"gui_toggle_keybar", "Show or hide the key bar"},
		{"gui_font_bigger", "Larger text"}, {"gui_font_smaller", "Smaller text"}, {"gui_font_reset", "Normal text size"},
	}},
}

func (a *App) shortcutWord() string {
	a.on()
	off := a.Settings().DisabledShortcuts
	n := 0
	for _, g := range shortcuts {
		for _, it := range g.items {
			if it[0] == actionAttention && a.terminalsOnly() {
				continue
			}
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
						if it[0] == actionAttention && a.terminalsOnly() {
							continue
						}
						for _, k := range appui.DefaultChords[it[0]] {
							if !first {
								hairline(16)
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

func chordWords(chord string) string {
	parts := strings.Split(chord, "+")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " + ")
}

func sampleColor(label string, index int) {
	dark, light := col(appui.Dark.Ground), col(appui.Light.Ground)
	left, right := dark, light
	if label == "Colors" {
		left = both(appui.PhoneTokens(index == 1, false).Accent, appui.PhoneTokens(index == 1, true).Accent)
		right = both(appui.PhoneTokens(index == 1, false).Ground, appui.PhoneTokens(index == 1, true).Ground)
	} else if index == 1 {
		right = dark
	} else if index == 2 {
		left = light
	}
	row(s.Size(s.Px(18)), s.Radius(9), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(tone.Line2), s.Overflow(s.Clip), s.Background(right)).Children(func() {
		ui.Box().Style(s.Height(s.Fill), s.Width(8), s.Background(left))
	})
}

func choose(label, note string, v *ui.Signal[int], options ...string) {
	size, scale := ui.Current().Size(), textScale()
	column(s.Padding(16), s.Gap(12)).Children(func() {
		column(s.Gap(2)).Children(func() {
			txt(label, font.Name, tone.Text)
			if note != "" {
				txt(note, font.Line, tone.Text2)
			}
		})
		parts := ui.SegmentedBase(v)
		width := parts.Group.Size()
		under := func() bool {
			if label == "Language" && width.Get().Width < 340*scale() {
				return true
			}
			return scale() >= hugeText || len(options) > 2 && scale() >= largeText && size.Get().Width < 600
		}
		parts.Group.Label(label).Style(s.Align(s.Stretch), s.MinHeight(48), s.Radius(16), s.Background(tone.Fill), s.Direction(func() s.Axis {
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
					row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Center), s.Gap(8), s.Radius(12), s.Padding(6, 4), s.BorderWidth(1.5), s.BorderColor(func() s.Color {
						if on() {
							return tone.Accent
						}
						return s.Transparent
					}), s.Background(func() s.Color {
						if on() {
							return tone.Sel
						}
						return s.Transparent
					})).Children(func() {
						if label == "Appearance" || label == "Colors" {
							ui.Show(func() bool { return under() || len(options) == 2 || size.Get().Width >= 372*scale() }, func() { sampleColor(label, i) })
						}
						txt(o, font.Line, tone.Text2).Style(s.MinWidth(0), s.Shrink(1), s.TextAlign(s.Center), s.FontWeight(500), s.TextColor(func() s.Color {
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

func toggle(label, note string, v *ui.Signal[bool]) ui.Element {
	return toggleNote(label, note, v, nil)
}

func toggleNote(label, note string, v *ui.Signal[bool], brief func() bool) ui.Element {
	return ui.SwitchBase(v).Label(label+", "+note).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(16), s.MinHeight(56), s.NoShrink(true), pressStyle, dimStyle).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			txt(label, font.Name, tone.Text)
			if brief == nil {
				txt(note, font.Line, tone.Text2)
			} else {
				ui.Show(func() bool { return !brief() }, func() { txt(note, font.Line, tone.Text2) })
			}
		})
		switchFace(v.Get)
	})
}
