package phone

import (
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// readWidth is the most a page of text and rows takes of a wide window.
const readWidth = 600

// machineIn follows the machine of a page. It has only a name after the person
// forgot it.
func (a *App) machineIn(name string) func() Machine {
	return func() Machine {
		a.on()
		if m := a.machineOf(name); m != nil {
			return *m
		}
		return Machine{Name: name}
	}
}

func (a *App) machinePage(r Route) {
	of := a.machineIn(r.Machine)
	forget := func() {
		row(s.PaddingTop(28)).Children(func() {
			button("Forget this machine", lookDanger, func() { a.askForget(r.Machine) })
		})
	}
	a.sub(fixed(r.Machine), func() {
		ui.Show(func() bool {
			m := of()
			return a.lay.Get().Width >= appui.Expanded && m.Up() && m.Rights.May != nil
		}, func() {
			a.columns(func() { section("Connection", ""); a.machineFacts(of); forget() }, func() { a.machineRights(of) })
		}, func() {
			column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingTop(8)).Children(func() {
				a.machineFacts(of)
				a.machineRights(of)
				forget()
			})
		})
	})
}

func (a *App) machineFacts(of func() Machine) {
	ui.Show(func() bool { return !of().Up() }, func() {
		a.lostLink(of)
		ui.Box().Style(s.Height(16), s.NoShrink(true))
	})
	card(func() {
		ui.Show(func() bool { return of().Up() }, func() {
			fact("Status", func() string { return machineState(of()) }, nil)
			hairline(18)
		})
		ui.Show(func() bool { return of().Over() != "" }, func() {
			fact("Connected over", func() string { return overWords(of()) }, nil)
			hairline(18)
		})
		fact(func() string {
			if len(of().Addrs) > 1 {
				return "Addresses"
			}
			return "Address"
		}, func() string { return strings.Join(of().Addrs, "\n") }, nil)
		ui.Show(func() bool { return of().Status.DaemonVersion != "" }, func() {
			hairline(18)
			fact("tuios", func() string {
				if v := of().Status.DaemonVersion; v != "dev" {
					return v
				}
				return "Test build"
			}, nil)
		})
		hairline(18)
		fact("Projects", func() string { return strconv.Itoa(len(of().State.Sessions)) }, nil)
		hairline(18)
		fact("Agents", func() string { return strconv.Itoa(agentsIn(of())) }, nil)
	})
	ui.Show(func() bool { return a.tailnetWarning(of()) != "" }, func() {
		txt(func() string { return a.tailnetWarning(of()) }, font.Line, tone.Text2).Style(s.PaddingTop(12))
	})
	ui.Show(func() bool { return of().Status.Detail != "" }, func() { a.details(func() string { return of().Status.Detail }) })
}

// details keeps the exact words of a problem behind one touch, to read or to
// copy for somebody who helps.
func (a *App) details(words func() string) {
	open := ui.NewSignal(false)
	column(s.Gap(4), s.PaddingTop(8), s.Align(s.Stretch)).Children(func() {
		tap("Details", func() { open.Set(!open.Peek()) }).Expanded(open).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.AlignSelf(s.Start), s.Gap(6), s.MinHeight(touch), s.PaddingRight(12), s.Radius(controlRadius)).Children(func() {
			txt("Details", font.Section, tone.Text2)
			ui.Show(open, func() { Icon("chevron-down", 18, tone.Text3) }, func() { Icon("chevron-right", 18, tone.Text3) })
		})
		ui.Show(open, func() {
			row(s.Gap(4), s.Align(s.Start), s.Padding(4, 4, 4, 16), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well)).Children(func() {
				mono(words, fontCode, tone.Text2).Selectable().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingY(14))
				iconButton("copy", "Copy the details", func() { a.copy(ui.Untrack(words)) })
			})
		})
	})
}

// holdMachine gives el the menu of a machine. face draws what the menu shows of
// it.
func (a *App) holdMachine(el ui.Element, of func() Machine, face func()) ui.Element {
	return a.onHold(el, ui.Untrack(of).Name, face, func() []act {
		m := of()
		out := []act{{icon: "laptop", name: "Open the machine", run: func() {
			a.Open(Route{Kind: routeMachine, Machine: m.Name, Title: m.Name}, a.isWide())
		}}}
		if m.Status.State == dc.TransportDown {
			out = append(out, act{icon: "refresh-cw", name: "Try again", run: func() { a.B.Retry(m.Name) }})
		}
		if len(m.Addrs) > 0 {
			out = append(out, act{icon: "copy", name: "Copy the address", run: func() { a.copy(m.Addrs[0]) }})
		}
		return append(out, act{icon: "trash-2", name: "Forget this machine", danger: true, run: func() { a.askForget(m.Name) }})
	})
}

func (a *App) askForget(name string) {
	a.askSure("Forget "+name+"?", "To connect again, you must add this machine again.", "Forget", func() {
		if err := a.B.Forget(name); err != nil {
			a.Toast("Could not forget " + name + ". Try again.")
			return
		}
		a.later(func() {
			a.forgetTalks(name)
			if r, ok := a.peekTop(); ok && r.Kind == routeMachine && r.Machine == name {
				a.back()
			}
		})
	})
}

// lostLink says why a machine does not answer and what to do, in one card.
func (a *App) lostLink(of func() Machine) {
	card(func() {
		column(s.Padding(16, 18, 18, 18), s.Gap(14)).Children(func() {
			row(s.Gap(12), s.Align(s.Start)).Children(func() {
				ui.Show(func() bool { return of().Status.State == dc.TransportDown }, func() {
					Icon("circle-alert", 20, tone.Need).Style(s.MarginTop(1), s.AlignSelf(s.Start))
				}, func() { ui.Spinner().Style(s.Size(s.Px(18)), s.MarginTop(2), s.AlignSelf(s.Start)) })
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					txt(func() string { return awayWords(of()) }, font.Name, tone.Text)
					ui.Show(func() bool { return whyAway(of()) != "" }, func() {
						txt(func() string { return whyAway(of()) }, font.Line, tone.Text2)
					})
					ui.Show(func() bool { return a.lastSeen(of()) != "" }, func() {
						txt(func() string { a.clock.Get(); return a.lastSeen(of()) }, font.Line, tone.Text2)
					})
				})
			})
			ui.Show(func() bool { return of().PairAgain }, func() {
				button("Pair again", lookMain, a.goTo(routePair, "Add a machine"))
				a.retryButton(lookPlain, func() []Machine { return []Machine{of()} })
			}, func() {
				ui.Show(func() bool { return of().SignIn && a.Hooks.Tailnet != nil }, func() {
					button("Sign in with Tailscale", lookMain, a.goTo(routeTailscale, "Tailscale"))
					a.retryButton(lookPlain, func() []Machine { return []Machine{of()} })
				}, func() {
					a.retryButton(lookMain, func() []Machine { return []Machine{of()} })
				})
			})
		})
	})
}

// awayWords says what is wrong with a machine that is away. A machine that
// refuses this device does answer.
func awayWords(m Machine) string {
	switch {
	case m.Status.State != dc.TransportDown:
		return "Connecting to " + m.Name
	case m.NoRoute:
		return m.Name + " does not answer"
	}
	return m.Name + " is not connected"
}

// whyAway is the reason that a machine is away with the next step, or empty
// while the app connects.
func whyAway(m Machine) string {
	switch {
	case m.Up() || m.Status.State != dc.TransportDown:
		return ""
	case m.Advice != "":
		return m.Advice
	}
	return m.Status.Text
}

// retryButton connects to the machines that are away. It says so for a second
// at least, so that a retry that fails at once still shows.
func (a *App) retryButton(look look, away func() []Machine) ui.Element {
	held := ui.NewSignal(false)
	busy := func() bool {
		if held.Get() {
			return true
		}
		for _, m := range away() {
			if m.Status.State == dc.TransportDown {
				return false
			}
		}
		return true
	}
	return button(func() string {
		if busy() {
			return "Connecting"
		}
		return "Try again"
	}, look, func() {
		held.Set(true)
		a.after(time.Second, func() { held.Set(false) })
		for _, m := range ui.Untrack(away) {
			if !m.Up() {
				a.B.Retry(m.Name)
			}
		}
	}).Disabled(busy)
}

func machineState(m Machine) string {
	if m.Status.RTTMillis > 0 {
		return "Connected, " + strconv.Itoa(m.Status.RTTMillis) + " ms"
	}
	return "Connected"
}

func overWords(m Machine) string {
	way := m.wayWords()
	if way == "" || m.Addr == "" {
		return m.Over()
	}
	way = strings.TrimPrefix(way, "over ")
	return strings.ToUpper(way[:1]) + way[1:] + ", " + strings.TrimPrefix(m.Addr, "tuios://")
}

// fact is a row with a name and a value. The value goes under the name when
// both do not fit on one line.
func fact[V ui.StringValue](name V, value func() string, clr *s.Color) {
	ink := tone.Text2
	if clr != nil {
		ink = *clr
	}
	row(s.MinHeight(52), s.Padding(14, 18), s.GapX(16), s.GapY(4), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
		txt(name, font.Name, tone.Text)
		txt(value, font.Line, ink).Style(s.MinWidth(0))
	})
}

// seenAgo says how long ago the app read the agents of a machine.
func seenAgo(now, at time.Time) string {
	if at.IsZero() {
		return ""
	}
	n, unit := 0, ""
	switch d := now.Sub(at); {
	case d < time.Minute:
		return "seen just now"
	case d < time.Hour:
		n, unit = int(d/time.Minute), "minute"
	case d < 24*time.Hour:
		n, unit = int(d/time.Hour), "hour"
	default:
		n, unit = int(d/(24*time.Hour)), "day"
	}
	if n > 1 {
		unit += "s"
	}
	return "seen " + strconv.Itoa(n) + " " + unit + " ago"
}
