package phone

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type pairState struct {
	typed, name *ui.Signal[string]
	link        string
	busy        bool
	step        PairStep
	named       bool
	fail        *PairError
	done        string
	note        string
	dead        string
	asked       bool
	waits       bool
	fresh       bool
	stop        context.CancelFunc
	gen         int
}

type pairPhase int

const (
	pairScans pairPhase = iota
	pairCompares
	pairIsDone
	pairAsksName
	pairFailedAt
)

func (p *pairState) phase() pairPhase {
	switch {
	case p.busy:
		return pairCompares
	case p.done != "":
		return pairIsDone
	case p.named:
		return pairAsksName
	case p.fail != nil:
		return pairFailedAt
	}
	return pairScans
}

func (p *pairState) reset() {
	p.busy, p.step, p.named, p.fail, p.done, p.note, p.asked, p.waits = false, PairStep{}, false, nil, "", "", false, false
}

const (
	cameraSide  = 380
	cameraLeast = 170
	aimSide     = 250
	aimMargin   = 44
	aboveCamera = 190
	pairColumns = 620
	lowColumns  = 400
	shortWindow = 500
)

func isPairLink(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "tuios://pair") }

func scanSize(room, window float32) (camera, aim float32) {
	camera = min(cameraSide, room, max(window-aboveCamera, cameraLeast))
	return camera, min(aimSide, camera-aimMargin)
}

const firstPair = 1

func (a *App) pairPage(r Route) {
	p := &a.pair
	if !p.busy && !p.fresh {
		named := p.named
		p.reset()
		p.named = named
	}
	p.fresh = false
	ui.DynamicOn(func() pairPhase {
		a.on()
		return p.phase()
	}, func(now pairPhase) {
		a.sub(fixed(r.Title), func() {
			if now == pairScans {
				a.pairScan(r.N == firstPair)
				return
			}
			column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingTop(a.stepTop(8)), s.Gap(20)).Children(func() {
				switch now {
				case pairCompares:
					a.pairCompare()
				case pairIsDone:
					a.pairDone()
				case pairAsksName:
					a.nameAgain()
				case pairFailedAt:
					a.pairFailed()
				}
			})
		})
	})
	at := func(ph pairPhase) func() bool { return func() bool { a.on(); return p.phase() == ph } }
	ui.Show(at(pairAsksName), func() { a.mainAtEdge(a.nameOnce) })
	ui.Show(at(pairCompares), func() { a.mainAtEdge(a.pairWaits) })
	ui.Show(func() bool { return at(pairIsDone)() && a.isUp(p.done) && a.pinPairHome() }, func() { a.edgeButton(a.pairHome) })
}

func (a *App) camera() CameraState {
	switch {
	case a.Hooks.Scan == nil:
		return CameraNone
	case a.Hooks.Camera == nil:
		return CameraOn
	}
	return a.Hooks.Camera()
}

func (a *App) pairShows() bool {
	r, over := a.top()
	return over && r.Kind == routePair && !a.newOpen.Get() && !a.away.Get()
}

type scanShape struct {
	camera CameraState
	wide   bool
	low    bool
}

func (a *App) pairScan(first bool) {
	size := ui.Current().Size()
	home := ui.Untrack(a.tab.Get) == TabHome
	room := func() float32 {
		w := size.Get().Width - 2*margin
		if a.wide() {
			w -= railWidth
			if home && !a.alone() {
				w -= a.listWidth()
			}
		}
		return w
	}
	ask := func() {
		if p := &a.pair; !p.asked && a.Hooks.AskCamera != nil {
			p.asked = true
			a.Hooks.AskCamera()
		}
	}
	if !first {
		ui.Watch(func() bool {
			a.on()
			return a.camera() == CameraAsk && a.pairShows()
		}, func(visible, _ bool) {
			if visible {
				ask()
			}
		})
	}
	scanner := func(cam CameraState, high func() float32) {
		if first && cam == CameraAsk {
			button("Scan the code", lookMain, ask)
			return
		}
		a.scanner(cam, high)
	}
	ui.DynamicOn(func() scanShape {
		a.on()
		w := size.Get()
		cam := a.camera()
		if first && cam == CameraAsk {
			return scanShape{camera: cam}
		}
		return scanShape{camera: cam, wide: room() >= pairColumns && cam != CameraNone, low: w.Height < shortWindow && w.Width > w.Height && room() >= lowColumns && (cam == CameraOn || cam == CameraAsk)}
	}, func(is scanShape) {
		high := func(room float32) float32 {
			camera, _ := scanSize(room, size.Get().Height)
			return camera
		}
		switch {
		case is.wide:
			side := func() float32 { return high((room() - 28) * 0.5) }
			ui.Row().Style(s.Width(s.Fill), s.MaxWidth(960), s.AlignSelf(s.Center), s.Gap(28), s.Align(s.Start), s.PaddingTop(a.stepTop(8))).Children(func() {
				column(s.NoShrink(true), s.Width(func() s.Length { return s.Px(side()) }), s.Gap(16)).Children(func() {
					scanner(is.camera, side)
					a.scanNote()
				})
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(readWidth), s.Gap(24)).Children(func() {
					pairSteps(is.camera)
					a.pairOther(is.camera)
				})
			})
		case is.low:
			side := func() float32 { return high(room()) }
			column(s.Gap(20), s.PaddingTop(8)).Children(func() {
				row(s.Gap(20)).Children(func() {
					column(s.NoShrink(true), s.Width(func() s.Length { return s.Px(side()) })).Children(func() { scanner(is.camera, side) })
					column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() { pairSteps(is.camera) })
				})
				a.scanNote()
				a.pairOther(is.camera)
			})
		default:
			column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.Gap(20), s.PaddingTop(a.stepTop(8))).Children(func() {
				pairSteps(is.camera)
				if is.camera != CameraNone {
					scanner(is.camera, func() float32 { return min(high(room()), max(cameraLeast, size.Get().Height*0.26)) })
				}
				a.scanNote()
				a.pairOther(is.camera)
			})
		}
	})
}

func pairSteps(cam CameraState) {
	column(s.Gap(12)).Children(func() {
		txt("Run this in a terminal on the machine.", font.Line, tone.Text2)
		row(s.Gap(12), s.MinHeight(60), s.Padding(12, 16), s.Radius(16), s.Background(tone.Raised)).Children(func() {
			Icon("terminal", 22, tone.Accent)
			mono("tuios pair", font.Line, tone.Text).Selectable().Style(s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
		words := "Scan the code on the machine."
		if cam == CameraAsk {
			return
		}
		if cam == CameraOff || cam == CameraNone {
			words = "Copy the link that it shows, and paste it here."
		}
		txt(words, font.Name, tone.Text).Style(s.PaddingTop(4))
	})
}

func pairStep(n string, content func()) {
	size := textSize(font.Section)
	side := func() float32 { return size() * 2 }
	row(s.Gap(12), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Size(func() s.Length { return s.Px(side()) }), s.Radius(func() float32 { return side() / 2 }), s.Background(tone.Accent.Alpha(0.12)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			txt(n, font.Section, tone.Text).Style(s.FontFeatures("tnum"))
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingTop(1), s.Gap(8)).Children(content)
	})
}

func (a *App) scanner(cam CameraState, high func() float32) {
	if cam == CameraOff {
		card(func() {
			column(s.Padding(18), s.Gap(12)).Children(func() {
				row(s.Gap(12), s.Align(s.Start)).Children(func() {
					Icon("circle-alert", 20, tone.Need).Style(s.MarginTop(1), s.AlignSelf(s.Start))
					column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
						txt("tuios is not allowed to use the camera.", font.Name, tone.Text)
						txt("Allow the camera in the device settings, or paste the link.", font.Line, tone.Text2)
					})
				})
				if a.Hooks.CameraSettings != nil {
					button("Open the device settings", lookPlain, a.Hooks.CameraSettings)
				}
			})
		})
		return
	}
	if cam == CameraAsk {
		column(s.Padding(20), s.Gap(12), s.Align(s.Center), s.Justify(s.Center), s.Radius(20), s.Background(tone.Accent.Alpha(0.08))).Children(func() {
			Icon("camera", 32, tone.Accent)
			txt("Allow the camera to scan the code.", font.Line, tone.Text).Style(s.TextAlign(s.Center))
		})
		return
	}
	black := s.RGB(0, 0, 0)
	ui.Box().Label("Camera").Style(s.Height(func() s.Length { return s.Px(high()) }), s.NoShrink(true), s.Radius(24), s.Overflow(s.Clip), s.Background(black), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Show(a.pairShows, func() {
			active := true
			a.Hooks.Scan(func(code string) {
				a.later(func() {
					if active && !a.away.Peek() {
						a.scanned(code)
					}
				})
			}).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
			ui.OnCleanup(func() {
				active = false
				if a.Hooks.ScanDone != nil {
					a.Hooks.ScanDone()
				}
			})
			aim := func() s.Length { return s.Px(min(aimSide, high()-aimMargin)) }
			ui.Box().Label("Aim here").Role(ui.RoleImage).Style(s.Width(aim), s.Height(aim), s.Radius(24), s.BorderWidth(3), s.BorderColor(s.RGBA(255, 255, 255, 0.9)))
		})
	})
}

func (a *App) scanned(code string) {
	p := &a.pair
	if p.phase() != pairScans {
		return
	}
	switch {
	case !isPairLink(code):
		p.note = "This is not a code from tuios pair. Scan the code that tuios pair shows on the machine."
	case strings.TrimSpace(code) == p.dead:
		p.note = "This is the old code. Run tuios pair again, then scan the new code."
	default:
		a.startPair(code, "")
	}
}

func (a *App) scanNote() { a.problem(a.pairNote) }

func (a *App) pairNote() string {
	a.on()
	return a.pair.note
}

func (a *App) problem(text func() string) {
	ui.Show(func() bool { return text() != "" }, func() {
		row(s.Gap(10), s.Padding(14, 16), s.Radius(16), s.Background(tone.Well), s.Align(s.Start)).Role(ui.RoleStatus).Children(func() {
			Icon("circle-alert", 18, tone.Need).Style(s.MarginTop(1), s.AlignSelf(s.Start))
			txt(text, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
	})
}

func (a *App) pairOther(cam CameraState) {
	p, clip := &a.pair, ui.Current().Clipboard()
	column(s.Gap(10)).Children(func() {
		if cam == CameraOn || cam == CameraAsk {
			txt("Or paste the link from the terminal.", font.Line, tone.Text2)
		}
		box := row(s.MinHeight(56), s.NoShrink(true), s.Radius(16), s.Background(tone.Fill), s.PaddingRight(4), s.Gap(8))
		overKeys(box, a.pairNote)
		box.Children(func() {
			in := pillText("Link from tuios pair", "Link", p.typed).Keyboard(ui.KeyboardURL).ReturnKey(ui.ReturnGo).OnSubmit(a.pairTyped)
			exact(in)
			in.Style(s.PaddingLeft(20), monoFace(font.Line))
			ui.Show(func() bool { return strings.TrimSpace(p.typed.Get()) == "" }, func() {
				button("Paste", lookMain, func() { a.pastePair(clip.Text()) }).Style(s.Radius(12), s.MinHeight(48))
			}, func() {
				button("Connect", lookMain, a.pairTyped).Style(s.Radius(12), s.MinHeight(48))
			})
		})
	})
	a.otherConnections()
}

func (a *App) otherConnections() {
	card(func() {
		first := true
		if _, _, open, ok := a.tailscaleWay(); ok {
			item{Icon: "wifi", Name: a.tailscaleName, Line: a.tailscaleLine, First: true, Tap: open}.show()
			first = false
		}
		item{Icon: "keyboard", Name: fixed("Type an address"), Line: fixed("For a machine with SSH"), First: first, Tap: a.goTo(routeAdd, "Type an address")}.show()
	})
}

func (a *App) pastePair(text string) {
	text = strings.TrimSpace(text)
	if !isPairLink(text) {
		a.change(func() {
			a.pair.note = "The clipboard has no link from tuios pair. Copy the link that starts with tuios://pair."
		})
		return
	}
	a.pair.typed.Set(text)
	a.pairTyped()
}

func (a *App) pairTyped() {
	link := a.pair.typed.Peek()
	a.change(func() {
		if !isPairLink(link) {
			a.pair.note = "This is not a link from tuios pair. Paste the link that starts with tuios://pair."
			return
		}
		a.startPair(link, "")
	})
}

func (a *App) pairCompare() {
	p := &a.pair
	who := func() string {
		a.on()
		return p.step.Machine
	}
	c := ui.Current()
	ui.Watch(func() PairStep { a.on(); return p.step }, func(step, _ PairStep) {
		if step.Machine != "" && len(step.Check) == 6 {
			c.Announce("Compare the code on " + step.Machine + ". " + strings.Join(strings.Split(step.Check, ""), " ") + ". Tap Cancel if the codes differ.")
		}
	})
	size := c.Size()
	brief := func(compact bool) bool { return compact || size.Get().Height < 640 }
	ui.Show(func() bool { return who() != "" }, func() {
		card(func() {
			ui.DynamicOn(a.pairWaitBelow, func(compact bool) {
				label, gap, inset := "Code on this device", float32(16), float32(12)
				if compact {
					label, gap, inset = "Device code", 8, 8
				}
				column(s.Padding(gap, 16), s.Gap(gap)).Children(func() {
					if compact {
						txt(who, font.Name, tone.Text).Role(ui.RoleHeading)
					} else {
						machineHead(who, nil)
					}
					column(s.Gap(4), s.Padding(inset, 4), s.Align(s.Center), s.Radius(14), s.Background(tone.Accent.Alpha(0.08))).Children(func() {
						txt(label, font.Line, tone.Text2).Style(s.TextAlign(s.Center))
						txt(func() string {
							a.on()
							return checkWords(p.step.Check)
						}, appui.Font{Size: 44, Line: 52, Weight: 600}, tone.Text).Style(s.FontFeatures("tnum"), s.LetterSpacing(1), s.TextAlign(s.Center), s.MaxWidth(s.Percent(100)))
					})
					row(s.Gap(8), s.Align(s.Start)).Children(func() {
						Icon("circle-alert", 20, tone.Need)
						txt(func() string {
							if brief(compact) {
								return "Codes match? Accept on " + who() + ". If not, tap Cancel."
							}
							return "Tap Cancel if the codes differ."
						}, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
					})
				})
			})
		})
		ui.Show(func() bool { return !brief(a.pairWaitBelow()) }, func() {
			column(s.Gap(12)).Children(func() {
				pairStep("1", func() {
					txt(func() string { return "Check that " + who() + " shows the same code." }, font.Body, tone.Text)
				})
				pairStep("2", func() {
					txt(func() string { return "Accept this device on " + who() + "." }, font.Body, tone.Text)
				})
			})
		})
	})
	ui.Show(func() bool { return !a.pinned() }, a.pairWaits)
	ui.Show(a.pairWaitBelow, a.pairProgress)
}

func (a *App) pairWaitBelow() bool {
	return a.pinned() && a.scale() >= largeText
}

func (a *App) pairProgress() {
	row(s.Gap(12), s.Grow(1), s.MinWidth(0)).Role(ui.RoleStatus).Children(func() {
		ui.Spinner().Style(s.Size(s.Px(18)))
		txt(func() string {
			a.on()
			if a.pair.step.Machine != "" {
				return "Waiting for the machine"
			}
			return "Reading the code"
		}, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
	})
}

func (a *App) pairWaits() {
	row(s.Gap(12)).Children(func() {
		ui.Show(func() bool { return !a.pairWaitBelow() }, a.pairProgress)
		button("Cancel", lookPlain, func() { a.change(a.stopPair) }).Style(s.Grow(func() float32 {
			if a.pairWaitBelow() {
				return 1
			}
			return 0
		}))
	})
}

func (a *App) pinPairHome() bool { return a.pinned() || a.scale() >= hugeText }

func (a *App) pairHome() {
	name := a.pair.done
	of := a.machineIn(name)
	home := func() {
		a.setSettings(func(set *Settings) { set.HomeAsked = true })
		a.change(a.pair.reset)
		a.routers[a.tab.Peek()].Reset("/")
		a.SetTab(TabHome)
	}
	target := func() Route {
		m := of()
		if a.pair.waits || a.agentsOn(name) || !m.Up() || !m.State.Fresh() {
			return Route{}
		}
		switch len(m.State.Sessions) {
		case 0:
			return Route{Machine: name}
		case 1:
			session := m.State.Sessions[0].Name
			return Route{Kind: routeSession, Machine: name, Session: session, Title: session}
		}
		return Route{}
	}
	ui.DynamicOn(target, func(r Route) {
		if r.Machine == "" {
			button("Open Home", lookMain, home)
			return
		}
		label := "Open terminal"
		if r.Session == "" {
			label = "Start a terminal"
		}
		button(label, lookMain, func() {
			same := r == ui.Untrack(target)
			home()
			if !same {
				return
			}
			if r.Session == "" {
				a.newSession(name)
				return
			}
			a.openFromHome(r)
		})
	})
}

func checkWords(code string) string {
	if len(code) != 6 {
		return code
	}
	return code[:3] + " " + code[3:]
}

func machineHead(name func() string, dot func() s.Color) {
	row(s.Gap(12)).Children(func() {
		ui.Box().Style(s.Size(s.Px(48)), s.Radius(appui.TileRadius(48)), s.Background(tone.Fill2), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			Icon("laptop", 24, tone.Text)
			if dot != nil {
				ui.Box().Style(s.Position(s.Absolute), s.Top(-4), s.Right(-4), s.Size(s.Px(16)), s.Radius(8), s.Background(dot), s.BorderWidth(2), s.BorderColor(tone.Ground))
			}
		})
		txt(name, font.Sheet, tone.Text).Role(ui.RoleHeading).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(titleSize()))
	})
}

func (a *App) pairDone() {
	p := &a.pair
	name := p.done
	of := a.machineIn(name)
	up := func() bool { return of().Up() }
	down := func() bool { return of().Status.State == dc.TransportDown }
	c := ui.Current()
	ui.Watch(up, func(connected, _ bool) {
		if connected {
			c.Announce(name + " is connected.")
		}
	})
	machineHead(fixed(name), func() s.Color { return machineLamp(of()).color() })
	column(s.Gap(6)).Children(func() {
		txt(func() string {
			switch {
			case up():
				return name + " is connected."
			case down():
				return name + " is saved, but it is not connected."
			}
			return name + " is saved."
		}, font.Name, tone.Text).Role(ui.RoleStatus)
		row(s.Gap(10)).Children(func() {
			ui.Show(func() bool { return !up() && !down() }, func() { ui.Spinner().Style(s.Size(s.Px(18))) })
			txt(func() string {
				switch {
				case up():
					if a.agentsOn(name) {
						return "Home shows its agents."
					}
					if !of().State.Fresh() {
						return "Reading the terminals"
					}
					switch sessions := of().State.Sessions; len(sessions) {
					case 0:
						return "No terminals are open."
					case 1:
						return "The terminal " + sessions[0].Name + " is ready."
					}
					return "Choose a terminal on Home."
				case down():
					return whyAway(of())
				}
				return "Connecting"
			}, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
	})
	if p.waits {
		column(s.Gap(10)).Children(func() {
			txt("One step is left on "+name+". Run this command there, in a terminal outside tuios.", font.Line, tone.Text)
			a.codeBox("tuios config apply", "tuios config apply")
			txt("Until then, this device cannot do all that you allowed.", font.Line, tone.Text2)
		})
	}
	ui.Show(up, func() {
		if !a.Settings().HomeAsked && a.agentsOn(name) {
			column(s.Gap(14), s.PaddingTop(8)).Children(func() {
				txt("Choose a Home view", font.Name, tone.Text).Role(ui.RoleHeading)
				a.homeViewChoice(true)
				txt("You can change it later at the top of Home.", font.Line, tone.Text2).Style(s.TextAlign(s.Center))
			})
		}
		ui.Show(func() bool { return !a.pinPairHome() }, a.pairHome)
	}, func() {
		column(s.Gap(10)).Children(func() {
			ui.Show(down, func() { a.retryButton(lookMain, func() []Machine { return []Machine{of()} }) })
			button("Done", lookPlain, func() {
				a.change(p.reset)
				a.back()
			})
		})
	})
}

func (a *App) pairFailed() {
	p := &a.pair
	f := p.fail
	if f.Machine != "" {
		machineHead(fixed(f.Machine), func() s.Color { return tone.Err })
	}
	column(s.Gap(4), s.Padding(16), s.Radius(16), s.Background(tone.Fill)).Role(ui.RoleStatus).Children(func() {
		txt(f.Text, font.Name, tone.Text)
		if f.Next != "" {
			txt(f.Next, font.Line, tone.Text2)
		}
	})
	column(s.Gap(10)).Children(func() {
		again := lookMain
		if f.Fault == PairUnreachable {
			again = lookPlain
			button("Try again", lookMain, func() { a.change(func() { a.startPair(p.link, p.name.Peek()) }) })
		}
		button(func() string {
			a.on()
			if st := a.camera(); st == CameraOff || st == CameraNone {
				return "Use another link"
			}
			return "Scan again"
		}, again, func() {
			a.change(func() { p.fail, p.note = nil, "" })
			p.name.Set("")
		})
		button("Type an address", lookQuiet, a.goTo(routeAdd, "Type an address"))
	})
}

func (a *App) sendName() {
	p := &a.pair
	if name := DeviceName(p.name.Peek()); name != "" {
		a.change(func() { a.startPair(p.link, name) })
	}
}

func (a *App) nameOnce() {
	button("Try again", lookMain, a.sendName).Disabled(func() bool { return DeviceName(a.pair.name.Get()) == "" })
}

func (a *App) nameAgain() {
	p := &a.pair
	if p.step.Machine != "" {
		machineHead(fixed(p.step.Machine), nil)
	}
	txt(ErrNameInUse.Error(), font.Body, tone.Text).Role(ui.RoleStatus)
	column(s.Gap(8)).Children(func() {
		exact(form("Name of this device", "tablet", "", p.name)).ReturnKey(ui.ReturnGo).OnSubmit(a.sendName)
		txt(func() string {
			raw := p.name.Get()
			name := DeviceName(raw)
			switch {
			case name == "":
				return "Use a letter from A to Z or a number."
			case name != raw:
				return "The machine uses " + name + "."
			default:
				return "You can use the same code."
			}
		}, font.Small, tone.Text2).Role(ui.RoleStatus)
	})
	column(s.Gap(10)).Children(func() {
		ui.Show(func() bool { return !a.pinned() }, a.nameOnce)
		button("Use another code", lookQuiet, func() {
			a.change(p.reset)
			p.name.Set("")
		})
	})
}

func form(label, hint, help string, value *ui.Signal[string]) *ui.TextInputElement {
	var in *ui.TextInputElement
	column(s.Gap(8)).Children(func() {
		txt(label, font.Section, tone.Text2).AccessHidden(true)
		in = pill(label, hint, value)
		if help != "" {
			txt(help, font.Small, tone.Text2)
		}
	})
	return in
}

func exact(in *ui.TextInputElement) *ui.TextInputElement {
	return in.Capitalize(ui.CapitalizeNone).Autocorrect(false)
}

func nextName(name string) string {
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		if n, err := strconv.Atoi(name[i+1:]); err == nil && n > 1 && n < 99 {
			return name[:i+1] + strconv.Itoa(n+1)
		}
	}
	return name + "-2"
}

func (a *App) stopPair() {
	p := &a.pair
	if p.stop != nil {
		p.stop()
	}
	p.gen++
	p.busy, p.step, p.dead = false, PairStep{}, strings.TrimSpace(p.link)
}

func (a *App) onPair() bool {
	r, over := a.peekTop()
	return over && r.Kind == routePair
}

func (a *App) startPair(link, name string) {
	p := &a.pair
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	if p.stop != nil {
		p.stop()
	}
	p.gen++
	gen := p.gen
	p.reset()
	p.busy, p.fresh = true, !a.onPair()
	p.link, p.stop = strings.TrimSpace(link), cancel
	p.name.Set(name)
	go func() {
		defer cancel()
		got, err := a.B.Pair(ctx, strings.TrimSpace(link), name, func(step PairStep) {
			a.later(func() {
				if p.gen == gen {
					p.step = step
				}
			})
		})
		a.later(func() { a.paired(gen, name, got, err) })
	}()
}

func (a *App) paired(gen int, name string, got Paired, err error) {
	p := &a.pair
	if err == nil && got.Was != "" && got.Was != got.Name {
		a.machineRenamed(got.Was, got.Name)
	}
	if p.gen != gen {
		if err == nil {
			a.say(got.Name+" is saved.", nil)
		}
		return
	}
	p.busy = false
	if errors.Is(err, ErrNameInUse) {
		if name == "" {
			name = a.B.DeviceName()
		}
		p.named = true
		p.name.Set(nextName(name))
		return
	}
	if err != nil {
		a.pairFault(err)
		return
	}
	p.typed.Set("")
	a.saved(got.Name)
	p.waits = got.Waits
}

func (a *App) saved(name string) {
	p := &a.pair
	p.reset()
	p.done = name
	a.feel(FeelDone)
	if !a.onPair() {
		a.say(name+" is saved.", nil)
	}
}

func (a *App) pairFault(err error) {
	a.feel(FeelWrong)
	p := &a.pair
	f, ok := errors.AsType[*PairError](err)
	if !ok {
		f = &PairError{Text: "The app could not pair with this machine.", Next: "Run tuios pair again. Use the new code.", Machine: p.step.Machine}
	}
	if f.Fault == PairNotACode {
		p.note = f.Error()
		return
	}
	if f.Fault != PairUnreachable {
		p.dead = p.link
	}
	p.fail = f
}

func renamedKey(was, now string) func(string) string {
	return func(k string) string {
		for _, kind := range []string{"", "thread-", "sheet-", pageDraft} {
			if rest, ok := strings.CutPrefix(k, kind+was+"\x00"); ok {
				return kind + now + "\x00" + rest
			}
		}
		return k
	}
}

func (a *App) machineRenamed(was, now string) {
	for _, u := range a.out.records() {
		if u.Machine == was {
			_ = a.out.change(u.ID, func(u *Unsent) { u.Machine = now })
		}
	}
	to := renamedKey(was, now)
	a.drafts, a.flying = moved(a.drafts, to), moved(a.flying, to)
	a.keepDrafts()
	a.renameNotes(to)
	if x := moved(a.Settings().Muted, to); !maps.Equal(x, a.Settings().Muted) {
		a.setSettings(func(all *Settings) { all.Muted = x })
	}
	a.loadTalks()
	for i := range a.savedTalks {
		if a.savedTalks[i].Machine == was {
			a.savedTalks[i].Machine = now
		}
	}
	a.writeTalks()
}

func moved[V any](m map[string]V, to func(string) string) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[to(k)] = v
	}
	return out
}
