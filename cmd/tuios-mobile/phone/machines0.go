//go:build mygo0

package phone

import (
	"context"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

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
			for i, m := range a.snap.Machines {
				last := i == len(a.snap.Machines)-1 || a.machineOpen(a.snap.Machines[i+1].Name)
				a.machineRow(c, s, m, last)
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

func (a *App) machineOpen(name string) bool {
	r := a.top()
	return r != nil && a.lay.Regions > 1 && r.Kind == routeMachine && r.Machine == name
}

func (a *App) machineRow(c *ui.Context, s *Style, m Machine, last bool) {
	dot := s.Text3
	switch m.Status.State {
	case dc.TransportUp:
		dot = s.Ok
	case dc.TransportDown:
		dot = s.Err
	}
	el := s.listRow(c, ui.Row(c.Key("m-"+m.Name)), a.machineOpen(m.Name), last, func(under ui.Color) { s.iconTile(c, "laptop", &dot, under) }, func() {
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
	body := ui.Scroll(c.Key("machine-" + r.Machine)).Grow(1).Basis(0)
	retryUntil := ui.Local(body, "retry", func() time.Time { return time.Time{} })
	if m.Status.State != dc.TransportDown {
		*retryUntil = time.Time{}
	}
	body.Children(func() {
		ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).MaxWidth(detailWidth).Children(func() {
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
				label := "Try again"
				left := retryUntil.Sub(a.now())
				if left > 0 {
					label = "Connecting"
					c.After(left)
				}
				if s.Pill(c.Key("retry"), label, btnPrimary, 48).Disabled(left > 0).Margin(8, 0).AlignSelf(ui.Start).Clicked() {
					*retryUntil = a.now().Add(time.Second)
					c.Invalidate()
					a.B.Retry(m.Name)
				}
			}
			a.machineRights(c, s, m)
			if m.Status.Detail != "" {
				s.Txt(c, m.Status.Detail, s.Type.Meta, s.Text3).Wrap().Padding(8, 4)
			}
			ui.Row(c).Padding(24, 0, 0, 0).Children(func() {
				if s.Pill(c.Key("forget"), "Forget this machine", btnDanger, 48).Background(s.Fill).Clicked() {
					name := m.Name
					a.askSure("Forget "+name+"?", "You must pair this machine again to connect.", "Forget", func() {
						if err := a.B.Forget(name); err != nil {
							a.Toast("Could not forget " + name + ". Try again.")
							return
						}
						a.pending <- func() {
							if top := a.top(); top != nil && top.Kind == routeMachine && top.Machine == name {
								a.leavePage()
							}
						}
						a.redraw()
					})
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
	a.fielded = false
	g.Children(rows)
}

const detailWidth = 640

func (a *App) field(c *ui.Context, s *Style, label, value string) (v ui.Element) {
	if a.fielded {
		s.Hairline(c, 16).MarginRight(16)
	}
	a.fielded = true
	ui.Row(c.Key("f-"+label)).MinHeight(52).Padding(14, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		s.Txt(c, label, s.Type.RowName, s.Text).Shrink(0)
		v = s.Txt(c, value, s.Type.RowLine, s.Text2).Grow(1).Basis(0).TextAlign(ui.End).Wrap().MaxLines(2)
	})
	return v
}

type addState struct {
	addr, user string
	busy       bool
	err        string
	stop       context.CancelFunc
	gen        int
}

func (a *App) addScreen(c *ui.Context, s *Style, alone bool) {
	a.header(c, s, "Type an address", "", alone, nil)
	st := &a.add
	ui.Scroll(c.Key("add")).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).MaxWidth(formWidth).Gap(16).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				a.input(c, s, "Address", &st.addr, "192.168.1.20 or studio.local", ui.KeyboardURL)
				s.Txt(c, "A name or an IP address. Add :PORT when SSH does not use port 22.", s.Type.Meta, s.Text3).Wrap()
			})
			ui.Column(c).Gap(8).Children(func() {
				a.input(c, s, "User", &st.user, "me", ui.KeyboardDefault)
				s.Txt(c, "Your user name on the machine. An address that starts with tuios:// needs no user.", s.Type.Meta, s.Text3).Wrap()
			})
			if st.err != "" {
				a.problem(c.Key("problem"), s, st.err)
			}
			ui.Row(c).Gap(12).Wrap().Children(func() {
				label := "Connect"
				if st.busy {
					label = "Connecting"
				}
				if s.Pill(c.Key("connect"), label, btnPrimary, 48).Disabled(st.busy || strings.TrimSpace(st.addr) == "").Clicked() {
					a.startAdd()
				}
				if st.busy && s.Pill(c.Key("cancel"), "Cancel", btnGhost, 48).Clicked() {
					st.stop()
					st.gen++
					st.busy = false
				}
			})
			a.group(c, s, func() {
				ui.Column(c).Padding(16).Gap(10).Children(func() {
					s.Txt(c, "Let this device in", s.Type.RowName, s.Text)
					s.Txt(c, "tuios pair does this for you. To do it by hand, add this line to ~/.ssh/authorized_keys on the machine.", s.Type.RowLine, s.Text2).Wrap()
					line := keyLine(a.B.DeviceName(), a.B.PublicKey())
					ui.Box(c).Padding(14, 16).Radius(12).Background(s.Well).Children(func() {
						s.Mono(c, line, appui.Font{Size: 12, Line: 18, Weight: 400}, s.Text).Wrap().Selectable()
					})
					if s.Pill(c.Key("copy"), "Copy the line", btnSecondary, 48).AlignSelf(ui.Start).Clicked() && a.Hooks.Copy != nil {
						a.Hooks.Copy(line)
						a.Toast("Copied the line.")
					}
				})
			})
			s.Txt(c, "For a machine that runs tuios server --listen, type tuios://HOST:PORT?pin=PIN. Run tuios server pin on the machine to see the pin.", s.Type.Meta, s.Text3).Wrap()
		})
	})
}

func keyLine(device, key string) string {
	return "command=\"tuios stdio-proxy --as " + device + "\",restrict " + strings.TrimSpace(key)
}

func (a *App) startAdd() {
	st := &a.add
	addr, user := strings.TrimSpace(st.addr), strings.TrimSpace(st.user)
	if isPairLink(addr) {
		*st = addState{}
		a.Open(Route{Kind: routePair}, a.lay.Regions > 1)
		a.startPair(addr, "")
		return
	}
	if name, host, ok := strings.Cut(addr, "@"); ok && !strings.Contains(addr, "://") {
		addr = host
		if user == "" {
			user = name
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	st.gen++
	st.busy, st.err, st.stop = true, "", cancel
	gen := st.gen
	go func() {
		defer cancel()
		name, err := a.B.Add(ctx, addr, user)
		a.pending <- func() {
			if st.gen != gen {
				return
			}
			st.busy = false
			if err != nil {
				st.err = err.Error()
				return
			}
			*st = addState{gen: gen}
			a.SetTab(TabMachines)
			a.toast, a.toastAt = "Connected to "+name+".", a.now()
			a.askNotify()
		}
		a.redraw()
	}()
}

func (a *App) input(c *ui.Context, s *Style, label string, v *string, ph string, kb ui.KeyboardType) {
	s.Txt(c, label, s.Type.Section, s.Text2)
	ui.Row(c).Height(52).Radius(26).Background(s.Well).Padding(0, 20).AlignItems(ui.Center).Children(func() {
		ui.TextInput(c.Key(label), v).Label(label).Placeholder(ph).PlaceholderColor(s.Text3).Padding(0).Font(UIFont).FontSize(16).TextColor(s.Text).
			Background(ui.Color{}).Border(0, ui.Color{}).Autocorrect(false).Capitalize(ui.CapitalizeNone).Keyboard(kb).Grow(1).Basis(0)
	})
}
