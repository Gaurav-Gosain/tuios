package phone

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) machines(c *ui.Context, s *Style, compact bool) {
	a.screenTitle(c, s, "Machines", func() {
		if s.IconButton(c.Key("add"), "plus", "Pair a machine", 48, true).Clicked() {
			a.Open(Route{Kind: routePair}, a.lay.Regions > 1)
		}
	})
	ui.Scroll(c.Key("machines")).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).Children(func() {
			if len(a.snap.Machines) == 0 {
				a.noMachines(c, s)
				return
			}
			for _, m := range a.snap.Machines {
				a.machineRow(c, s, m)
			}
			ui.Row(c).Padding(24, 0, 0, 0).Gap(12).Wrap().Children(func() {
				if s.Pill(c.Key("pair"), "Pair a machine", btnPrimary, 48).Clicked() {
					a.Open(Route{Kind: routePair}, a.lay.Regions > 1)
				}
				if s.Pill(c.Key("addr"), "Type an address", btnSecondary, 48).Clicked() {
					a.Open(Route{Kind: routeAdd}, a.lay.Regions > 1)
				}
			})
		})
	})
}

func (a *App) machineRow(c *ui.Context, s *Style, m Machine) {
	dot := s.Text3
	switch m.Status.State {
	case dc.TransportUp:
		dot = s.Ok
	case dc.TransportDown:
		dot = s.Err
	}
	el := ui.Row(c.Key("m-"+m.Name)).Gap(12).Padding(12, 0, 0, 0).Children(func() {
		ui.Box(c).Size(appui.PhoneTile, appui.PhoneTile).Radius(appui.TileRadius(appui.PhoneTile)).Background(s.Fill2).Center().Children(func() {
			Icon(c, "laptop", 16, s.Text2)
			ui.Box(c).Absolute().Top(-3).Right(-3).Size(12, 12).Radius(6).Background(dot).Border(2, s.Ground)
		})
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				s.Txt(c, m.Name, s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Shrink(1)
				s.Txt(c, m.Via, s.Type.RowLine, s.Text3).Grow(1).Basis(0)
				if n := m.State.Inbox.Count(); n > 0 {
					s.Txt(c, itoa(n)+" waiting", s.Type.Meta, s.Text3)
				}
			})
			line := machineLine(m)
			if m.Advice != "" {
				line += ". " + m.Advice
			}
			s.Txt(c, line, s.Type.RowLine, s.Text2).Wrap().MaxLines(4)
			ui.Box(c).Height(12)
			s.Hairline(c, 0)
		})
	})
	if el.Clicked() {
		a.Open(Route{Kind: routeMachine, Machine: m.Name, Title: m.Name}, a.lay.Regions > 1)
	}
}

func machineLine(m Machine) string {
	if m.Status.Text != "" {
		return m.Status.Text
	}
	switch m.Status.State {
	case dc.TransportUp:
		return "Connected"
	case dc.TransportConnecting:
		return "Connecting"
	}
	return "Not connected"
}

func (a *App) machineScreen(c *ui.Context, s *Style, r Route, alone bool) {
	var m *Machine
	for i := range a.snap.Machines {
		if a.snap.Machines[i].Name == r.Machine {
			m = &a.snap.Machines[i]
		}
	}
	a.header(c, s, r.Machine, "", alone, nil)
	if m == nil {
		return
	}
	ui.Scroll(c.Key("machine")).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).Gap(0).Children(func() {
			a.group(c, s, func() {
				a.field(c, s, "Status", machineLine(*m))
				if over := m.Over(); over != "" {
					a.field(c, s, "Connected over", over)
				}
				label := "Address"
				if len(m.Addrs) > 1 {
					label = "Addresses"
				}
				a.field(c, s, label, strings.Join(m.Addrs, "\n")).MaxLines(2 * len(m.Addrs))
				if m.Status.DaemonVersion != "" {
					a.field(c, s, "tuios", m.Status.DaemonVersion)
				}
				a.field(c, s, "Sessions", itoa(len(m.State.Sessions)))
				a.field(c, s, "Agents", itoa(len(m.State.Agents)))
			})
			if m.Status.State == dc.TransportDown {
				if m.Advice != "" {
					s.Txt(c, m.Advice, s.Type.RowLine, s.Text).Wrap().Padding(8, 4)
				}
				if s.Pill(c.Key("retry"), "Try again", btnPrimary, 48).Margin(8, 0).AlignSelf(ui.Start).Clicked() {
					a.B.Retry(m.Name)
				}
			}
			if m.Status.Detail != "" {
				s.Txt(c, m.Status.Detail, s.Type.Meta, s.Text3).Wrap().Padding(8, 4)
			}
			ui.Row(c).Padding(24, 0, 0, 0).Children(func() {
				if s.Pill(c.Key("forget"), "Forget this machine", btnDanger, 48).Clicked() {
					name := m.Name
					go func() {
						if err := a.B.Forget(name); err != nil {
							a.Toast(err.Error())
						}
					}()
					a.Back()
				}
			})
		})
	})
}

func (a *App) group(c *ui.Context, s *Style, rows func()) {
	g := ui.Column(c).Radius(16).Background(s.Raised).Margin(8, 0)
	if !s.Dark {
		g.Shadow(0, 1, 3, 0, ui.RGBA(20, 20, 30, 0.06)).Border(1, s.Line)
	}
	g.Children(rows)
}

func (a *App) field(c *ui.Context, s *Style, label, value string) (v ui.Element) {
	ui.Row(c.Key("f-"+label)).MinHeight(52).Padding(14, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		s.Txt(c, label, s.Type.RowName, s.Text).Shrink(0)
		v = s.Txt(c, value, s.Type.RowLine, s.Text2).Grow(1).Basis(0).TextAlign(ui.End).Wrap().MaxLines(2)
	})
	return v
}

type pairState struct {
	busy  bool
	step  string
	err   string
	done  string
	last  string
	typed string
	link  string
	named bool
	name  string
}

const (
	cameraHeight = 320
	aimSide      = 240
	aimMargin    = 40
	aboveCamera  = 170
)

func scanSize(window float32) (camera, aim float32) {
	camera = min(cameraHeight, max(window-aboveCamera, 160))
	return camera, min(aimSide, camera-aimMargin)
}

func (a *App) pairScreen(c *ui.Context, s *Style, alone bool) {
	a.header(c, s, "Pair a machine", "", alone, nil)
	ps := &a.pair
	ui.Scroll(c.Key("pair")).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).Gap(16).Children(func() {
			if ps.done != "" {
				ui.Column(c).Padding(16).Radius(16).Background(s.Raised).Gap(8).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						Icon(c, "check", 20, s.Ok)
						s.Txt(c, ps.done, s.Type.RowName, s.Text).Wrap()
					})
				})
				if s.Pill(c.Key("ok"), "Done", btnPrimary, 48).Clicked() {
					*ps = pairState{}
					a.SetTab(TabInbox)
				}
				return
			}
			if ps.named && !ps.busy {
				a.nameAgain(c, s)
				return
			}
			s.Txt(c, "On the machine, run tuios pair. Then point the camera at the code.", appui.Font{Size: 17, Line: 24, Weight: 400}, s.Text).Wrap()
			if !ps.busy && a.Hooks.Scan != nil {
				a.scanDrawn = true
				_, h := c.Size()
				camera, aim := scanSize(h)
				ui.Box(c.Key("camera")).Label("Camera").Height(camera).Radius(24).Clip().Background(ui.RGB(0, 0, 0)).Children(func() {
					a.Hooks.Scan(c, func(code string) {
						if code != ps.last && !ps.busy {
							ps.last = code
							a.startPair(code, "")
						}
					}).Fill()
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
						ui.Box(c.Key("aim")).Size(aim, aim).Radius(20).Border(2, ui.RGBA(255, 255, 255, 0.8)).Label("Aim here")
					})
				})
			}
			if ps.step != "" {
				s.Txt(c, ps.step, s.Type.RowLine, s.Text2).Wrap()
			}
			if ps.err != "" {
				s.Txt(c, ps.err, s.Type.RowLine, s.Err).Wrap()
				if s.Pill(c.Key("retry"), "Try again", btnPrimary, 48).AlignSelf(ui.Start).Clicked() {
					a.startPair(ps.link, ps.name)
				}
			}
			s.Txt(c, "Or paste the link that tuios pair shows.", s.Type.Meta, s.Text3)
			ui.Row(c).Height(52).Radius(26).Background(s.Well).Padding(0, 6, 0, 20).AlignItems(ui.Center).Gap(8).Children(func() {
				in := ui.TextInput(c.Key("link"), &ps.typed).Placeholder("tuios://pair?...").PlaceholderColor(s.Text3).Padding(0).Font(MonoFont).FontSize(14).
					TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).Autocorrect(false).Capitalize(ui.CapitalizeNone).Keyboard(ui.KeyboardURL).Grow(1).Basis(0)
				go1 := ui.ButtonBase(c.Key("go")).Size(48, 48).Radius(24).Background(s.Fill2).Center().Label("Pair").Children(func() {
					Icon(c, "arrow-right", 20, s.Text2)
				}).Clicked()
				if (in.Submitted() || go1) && strings.TrimSpace(ps.typed) != "" && !ps.busy {
					a.startPair(ps.typed, "")
				}
			})
			if s.Pill(c.Key("addr"), "Type an address instead", btnGhost, 48).Clicked() {
				a.Open(Route{Kind: routeAdd}, false)
			}
		})
	})
}

func (a *App) nameAgain(c *ui.Context, s *Style) {
	ps := &a.pair
	s.Txt(c, ps.err, s.Type.RowLine, s.Err).Wrap()
	a.input(c, s, "Name of this device", &ps.name, "tablet", ui.KeyboardDefault)
	ui.Row(c).Gap(12).Wrap().Children(func() {
		name := DeviceName(ps.name)
		if s.Pill(c.Key("again"), "Try again", btnPrimary, 48).Disabled(name == "").Clicked() {
			a.startPair(ps.link, name)
		}
		if s.Pill(c.Key("other"), "Use another code", btnSecondary, 48).Clicked() {
			*ps = pairState{}
		}
	})
	s.Txt(c, "The code still works. You do not need to run tuios pair again.", s.Type.Meta, s.Text3).Wrap()
}

func (a *App) startPair(link, name string) {
	ps := &a.pair
	ps.busy, ps.err, ps.step = true, "", "Sending the key of this device to the machine."
	ps.link, ps.last, ps.name = link, link, name
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		err := a.B.Pair(ctx, strings.TrimSpace(link), name, func(step string) {
			a.pending <- func() { ps.step = step }
			a.redraw()
		})
		a.pending <- func() {
			ps.busy = false
			if err != nil {
				ps.err, ps.step = err.Error(), ""
				if ps.named = errors.Is(err, ErrNameInUse); ps.named {
					if name == "" {
						name = a.B.DeviceName()
					}
					ps.name = name + "-2"
				}
				return
			}
			ps.done = "The machine is paired."
			ps.step, ps.named = "", false
			a.askNotify()
		}
		a.redraw()
	}()
}

type addState struct {
	addr, user string
	busy       bool
	err        string
}

func (a *App) addScreen(c *ui.Context, s *Style, alone bool) {
	a.header(c, s, "Type an address", "", alone, nil)
	st := &a.add
	ui.Scroll(c.Key("add")).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).Gap(12).Children(func() {
			s.Txt(c, "Give the address of the machine: host:port for ssh, or tuios://host:port?pin=PIN when it runs tuios server --listen. Run tuios server pin on the machine to see the pin.", s.Type.RowLine, s.Text2).Wrap()
			a.input(c, s, "Address", &st.addr, "machine.example:22", ui.KeyboardURL)
			a.input(c, s, "User", &st.user, "me", ui.KeyboardDefault)
			s.Txt(c, "Add this phone's key to authorized_keys on the machine, with command=\"tuios stdio-proxy --as phone\".", s.Type.Meta, s.Text3).Wrap()
			ui.Box(c).Padding(14, 16).Radius(16).Background(s.Well).Children(func() {
				s.Mono(c, a.B.PublicKey(), appui.Font{Size: 12, Line: 18, Weight: 400}, s.Text).Wrap().Selectable()
			})
			ui.Row(c).Gap(12).Children(func() {
				if s.Pill(c.Key("copy"), "Copy the key", btnSecondary, 48).Clicked() && a.Hooks.Copy != nil {
					a.Hooks.Copy(a.B.PublicKey())
					a.Toast("Copied the key.")
				}
				label := "Connect"
				if st.busy {
					label = "Connecting"
				}
				if s.Pill(c.Key("connect"), label, btnPrimary, 48).Disabled(st.busy || st.addr == "").Clicked() {
					st.busy, st.err = true, ""
					addr, user := strings.TrimSpace(st.addr), strings.TrimSpace(st.user)
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						err := a.B.Add(ctx, addr, user)
						a.pending <- func() {
							st.busy = false
							if err != nil {
								st.err = err.Error()
								return
							}
							*st = addState{}
							a.SetTab(TabMachines)
							a.askNotify()
						}
						a.redraw()
					}()
				}
			})
			if st.err != "" {
				s.Txt(c, st.err, s.Type.RowLine, s.Err).Wrap()
			}
		})
	})
}

func (a *App) input(c *ui.Context, s *Style, label string, v *string, ph string, kb ui.KeyboardType) {
	s.Txt(c, label, s.Type.Section, s.Text2)
	ui.Row(c).Height(52).Radius(26).Background(s.Well).Padding(0, 20).AlignItems(ui.Center).Children(func() {
		ui.TextInput(c.Key(label), v).Placeholder(ph).PlaceholderColor(s.Text3).Padding(0).Font(UIFont).FontSize(16).TextColor(s.Text).
			Background(ui.Color{}).Border(0, ui.Color{}).Autocorrect(false).Capitalize(ui.CapitalizeNone).Keyboard(kb).Grow(1).Basis(0)
	})
}
