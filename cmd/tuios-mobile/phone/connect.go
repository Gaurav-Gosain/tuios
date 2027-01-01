package phone

import (
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type reach int

const (
	reachWaits reach = iota
	reachNone
	reachSome
	reachLost
	reachIdle
)

func (a *App) reachNow() reach {
	a.on()
	up, down, agents := 0, 0, 0
	for _, m := range a.snap.Machines {
		agents += agentsIn(m) + len(m.State.Items)
		switch m.Status.State {
		case dc.TransportUp:
			up++
		case dc.TransportDown:
			down++
		}
	}
	n := len(a.snap.Machines)
	a.wasLost = up == 0 && n > 0 && (a.wasLost || down == n)
	switch {
	case n == 0:
		return reachNone
	case up > 0 && agents == 0 && down == 0:
		return reachIdle
	case up > 0:
		return reachSome
	case a.wasLost:
		return reachLost
	}
	return reachWaits
}

func (a *App) alone() bool {
	switch a.reach.Get() {
	case reachNone, reachIdle:
		return true
	case reachLost:
		a.on()
		for _, m := range a.snap.Machines {
			if agentsIn(m) > 0 {
				return false
			}
		}
		return true
	}
	return false
}

func (a *App) stepTop(least float32) func() float32 {
	size := ui.Current().Size()
	return func() float32 {
		if a.wide() {
			return size.Get().Height * 0.06
		}
		return least
	}
}

func (a *App) homeAlone() {
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	edge := func() bool {
		w, in := size.Get(), safe.Get()
		return a.pinned() && (w.Height-in.Top-in.Bottom < 640*a.scale() || w.Width-in.Left-in.Right < 360*a.scale())
	}
	a.scroll(false, func() {
		column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingTop(func() float32 {
			if a.reach.Get() == reachIdle {
				in := safe.Get()
				return max(16, (size.Get().Height-in.Top-in.Bottom-420*a.scale())/2)
			}
			return a.stepTop(16)()
		})).Children(func() {
			ui.DynamicOn(a.reach.Get, func(now reach) {
				switch now {
				case reachNone:
					a.homeOutbox()
					a.connect(edge)
				case reachIdle:
					a.homeOutbox()
					a.idle()
				default:
					a.lead(a.lostTitle, a.lostLine)
					a.lostMachines()
				}
			})
		})
	})
	ui.Show(func() bool { return a.reach.Get() == reachNone && edge() }, func() { a.mainAtEdge(a.firstMachine) })
}

func (a *App) lead(title, words func() string) {
	column(s.Gap(6), s.PaddingBottom(20)).Children(func() {
		txt(title, font.Title, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.6))
		txt(words, font.Body, tone.Text2)
	})
}

func (a *App) connect(edge func() bool) {
	ui.Show(a.simpleSteps, func() {
		txt("Connect a machine", font.Title, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.6), s.PaddingBottom(12))
	}, func() {
		a.lead(fixed("Connect a machine"), fixed("Follow your agents and answer their questions from this device."))
	})
	a.connectSteps(edge)
}

func (a *App) connectUnder() {
	column(s.Width(s.Fill), s.MaxWidth(600), s.AlignSelf(s.Center), s.PaddingTop(a.stepTop(0))).Children(func() {
		column(s.Gap(4), s.PaddingTop(8), s.PaddingBottom(16)).Children(func() {
			txt("Connect a machine", font.Header, tone.Text).Role(ui.RoleHeading)
			words := "Your projects and terminals are on it."
			if a.terminalsOnly() {
				words = "Connect to open a terminal or browse files."
			}
			txt(words, font.Body, tone.Text2)
		})
		a.connectSteps(never)
	})
}

func (a *App) scanStep() {
	txt(func() string {
		a.on()
		if a.camera() == CameraNone {
			return "Copy the link below the code. Tap Paste the link."
		}
		return "Scan the code with this device."
	}, font.Body, tone.Text)
}

func (a *App) firstMachine() {
	button(func() string {
		a.on()
		if a.camera() == CameraNone {
			return "Paste the link"
		}
		return "Scan the code"
	}, lookMain, a.goTo(routePair, "Add a machine"))
}

func (a *App) simpleSteps() bool {
	return a.scale() >= hugeText && a.width() < 420
}

func (a *App) connectSteps(edge func() bool) {
	command := func() {
		row(s.Gap(10), s.Radius(12), s.Background(tone.Well), s.Padding(12, 16)).Children(func() {
			ui.Show(func() bool { return !a.simpleSteps() }, func() { Icon("terminal", 18, tone.Accent) })
			mono("tuios pair", font.Command, tone.Text).Selectable().Style(s.MinWidth(0), s.Shrink(1), s.FontWeight(600))
		})
	}
	card(func() {
		column(s.Padding(16), s.Gap(16)).Children(func() {
			ui.Show(a.simpleSteps, func() {
				txt("Run this in the machine’s terminal.", font.Line, tone.Text)
				command()
				a.scanStep()
			}, func() {
				pairStep("1", func() { txt("Open a terminal on the machine.", font.Body, tone.Text) })
				pairStep("2", func() {
					txt("Run this command to get a code.", font.Body, tone.Text)
					command()
				})
				pairStep("3", a.scanStep)
			})
		})
	})
	txt("No tuios there yet? Get it from tuios.dev.", font.Line, tone.Text2).Style(s.Padding(12, 4, 0, 4))
	column(s.Gap(8), s.PaddingTop(16)).Children(func() {
		ui.Show(func() bool { return !edge() }, a.firstMachine)
		a.otherConnections()
	})
}

type workplace struct{ machine, session string }

func (a *App) firstPlace() workplace {
	a.on()
	var first workplace
	var last int64
	for _, m := range a.eligible {
		if !m.Up() {
			continue
		}
		if first.machine == "" {
			first.machine = m.Name
		}
		for _, x := range m.State.Sessions {
			if first.session == "" || x.LastActive > last {
				first, last = workplace{m.Name, x.Name}, x.LastActive
			}
		}
	}
	return first
}

func (a *App) idle() {
	at := ui.NewMemo(a.firstPlace)
	to := ui.NewMemo(func() place { a.on(); return a.nextPlace() })
	a.lead(func() string {
		if at.Get().session != "" {
			return "No agents yet"
		}
		return "What do you need done?"
	}, func() string {
		p := to.Get()
		if p.Folder == "" {
			return "Choose a folder on " + p.Machine + " for your agent. You can also open a terminal."
		}
		if w := at.Get(); w.machine == p.Machine && w.session != "" && a.folderOf(w.machine, w.session, "") == p.Folder {
			return w.session + " is open on " + w.machine + ". Describe the work, and an agent starts there."
		}
		return "Describe the work, and an agent starts in " + path.Base(p.Folder) + " on " + p.Machine + "."
	})
	column(s.Gap(16)).Children(func() {
		tap("Describe the work", func() { a.newOpen.Set(true) }).Style(cardStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(8, 8, 8, 20), s.MinHeight(64)).Children(func() {
			txt("Describe the work", font.Body, tone.Text3).Style(s.Grow(1), s.Basis(0))
			ui.Box().Style(s.Size(s.Px(48)), s.Radius(24), s.Background(tone.Fill2), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("arrow-up", 20, tone.Text2) })
		})
		card(func() {
			item{Icon: "terminal", First: true, Name: func() string {
				if p := at.Get(); p.session != "" {
					return "Open " + p.session
				}
				return "Open a terminal on " + at.Get().machine
			}, Line: func() string {
				if p := at.Get(); p.session != "" {
					return "A project on " + p.machine
				}
				return "For work without an agent"
			}, Tap: func() { a.openPlace(at.Peek()) }}.show()
		})
	})
}

func (a *App) openPlace(p workplace) {
	if p.session != "" {
		a.Open(Route{Kind: routeSession, Machine: p.machine, Session: p.session, Title: p.session}, false)
		return
	}
	if a.may(p.machine, "open") {
		a.createSession(p.machine, map[string]any{}, "The terminal did not open")
	}
}

func (a *App) lostTitle() string {
	a.on()
	down, silent := 0, 0
	for _, m := range a.snap.Machines {
		if m.Status.State == dc.TransportDown {
			down++
			if m.NoRoute {
				silent++
			}
		}
	}
	switch {
	case down == 0:
		return "Connecting"
	case len(a.snap.Machines) == 1:
		return awayWords(a.snap.Machines[0])
	case silent == down:
		return "No machine answers"
	}
	return "No machine is connected"
}

func (a *App) lostLine() string {
	a.on()
	if len(a.snap.Machines) == 1 {
		return whyAway(a.snap.Machines[0])
	}
	for _, m := range a.snap.Machines {
		if !m.NoRoute && m.Status.State == dc.TransportDown {
			return "Open a machine to see why."
		}
	}
	return "They are asleep, off, or on another network."
}

func (a *App) lostMachines() {
	column(s.Gap(20)).Children(func() {
		a.retryButton(lookMain, func() []Machine {
			a.on()
			return a.snap.Machines
		})
		a.homeOutbox()
		card(func() {
			a.machineItems(func() bool { return false }, func(m Machine) string {
				a.clock.Get()
				return lastWords(a, m)
			})
		})
		ui.Show(func() bool { return a.lastRead() != "" }, func() {
			txt(func() string { return "The agents are as they were at " + a.lastRead() + "." }, font.Line, tone.Text2)
		})
	})
}

func (a *App) lastRead() string {
	a.on()
	var at time.Time
	for _, m := range a.snap.Machines {
		if agentsIn(m) > 0 && m.State.Refreshed.After(at) {
			at = m.State.Refreshed
		}
	}
	if at.IsZero() {
		return ""
	}
	if a.now().Sub(at) > 20*time.Hour {
		return at.Format("15:04 on 2 January")
	}
	return at.Format("15:04")
}

type away struct {
	name, words, line string
	down              bool
}

func (a *App) awayMachines() { a.awayBut(func(Machine) bool { return false }) }

func (a *App) awayBut(shown func(Machine) bool) {
	rows := a.awayOnes(shown)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		column(s.PaddingTop(8)).Children(func() {
			ui.Show(func() bool { return len(rows.Get()) > 1 }, func() {
				open := ui.NewSignal(false)
				words := func() string { return plural(len(rows.Get()), "machine", "machines") + " not connected" }
				names := func() string {
					var out []string
					for _, w := range rows.Get() {
						out = append(out, w.name)
					}
					return strings.Join(out, ", ")
				}
				a.sheet(open, "Not connected", 0.86, func() {
					a.retryButton(lookPlain, func() []Machine {
						a.on()
						return slices.DeleteFunc(slices.Clone(a.snap.Machines), func(m Machine) bool { return m.Up() || shown(m) })
					})
					a.awayRows(rows, func() { open.Set(false) })
				})
				tap(words, func() { open.Set(true) }).Expanded(open.Get).Style(awayStyle).Children(func() {
					Icon("wifi-off", 20, tone.Err)
					column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						line(words, font.Name, tone.Text).Style(tabular)
						line(names, font.Line, tone.Text2)
					})
					Icon("chevron-up", 18, tone.Text3)
				})
			}, func() { a.awayRows(rows, func() {}) })
		})
	})
}

func (a *App) awayRows(rows *ui.Memo[[]away], leave func()) {
	column(s.Gap(8)).Children(func() {
		ui.For(rows, func(w away) string { return w.name }, func(w away) {
			a.holdMachine(a.awayRow(w, leave), a.machineIn(w.name), func() { a.awayRow(w, leave) })
		})
	})
}

func (a *App) awayOnes(shown func(Machine) bool) *ui.Memo[[]away] {
	return ui.NewMemoFunc(func() []away {
		a.on()
		a.clock.Get()
		var out []away
		for _, m := range a.snap.Machines {
			if m.Up() || shown(m) {
				continue
			}
			w := away{name: m.Name, words: awayWords(m), down: m.Status.State == dc.TransportDown}
			if agentsIn(m) > 0 {
				w.line = "Its agents show as they were."
			}
			if seen := a.lastSeen(m); seen != "" {
				w.line = strings.TrimSpace(seen + ". " + w.line)
			}
			out = append(out, w)
		}
		return out
	}, slices.Equal)
}

var awayStyle = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(12, 16), s.MinHeight(52), s.Radius(16), s.Background(tone.Fill))

func (a *App) awayRow(w away, leave func()) ui.Element {
	return tap(inWords(w.words, w.line), func() {
		leave()
		a.Open(Route{Kind: routeMachine, Machine: w.name, Title: w.name}, a.isWide())
	}).Style(awayStyle).Children(func() {
		if w.down {
			Icon("wifi-off", 20, tone.Err)
		} else {
			ui.Spinner().Style(s.Size(s.Px(16)))
		}
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			txt(w.words, font.Name, tone.Text)
			if w.line != "" {
				txt(w.line, font.Line, tone.Text2)
			}
		})
		Icon("chevron-right", 18, tone.Text3)
	})
}

func lastWords(a *App, m Machine) string {
	if m.State.AgentsDisabled {
		return machineWords(m)
	}
	words := agentCount(agentsIn(m))
	at := m.State.Refreshed
	if at.IsZero() {
		at = m.Seen
	}
	if ago := seenAgo(a.now(), at); ago != "" {
		words += ", " + ago
	}
	return words
}

func agentCount(n int) string {
	switch n {
	case 0:
		return "No agents"
	case 1:
		return "1 agent"
	}
	return strconv.Itoa(n) + " agents"
}
