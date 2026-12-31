package phone

import (
	"context"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

type addState struct {
	addr, user *ui.Signal[string]
	busy       bool
	err        string
	stop       context.CancelFunc
	gen        int
}

func (a *App) pairAt(addr string) {
	a.clearAdd()
	a.add.addr.Set(addr)
	a.Open(Route{Kind: routeAdd, Title: "Type an address"}, false)
}

func (a *App) addPage() {
	st := &a.add
	busy := func() bool {
		a.on()
		return st.busy
	}
	empty := func() bool { return strings.TrimSpace(st.addr.Get()) == "" }
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	tight := func() bool {
		in := safe.Get()
		return a.keyboardUp() && size.Get().Height-in.Top-in.Bottom < 380*a.scale()
	}
	problem := func() {
		a.problem(func() string {
			a.on()
			return st.err
		})
	}
	connect := func() {
		column(s.Gap(10)).Children(func() {
			button(func() string {
				if busy() {
					return "Connecting"
				}
				return "Connect"
			}, lookMain, a.startAdd).Style(s.When(tight, s.PaddingY(4))).Disabled(func() bool { return busy() || empty() })
			ui.Show(busy, func() {
				button("Cancel", lookQuiet, func() {
					a.change(func() {
						st.stop()
						st.gen++
						st.busy = false
					})
				})
			})
		})
	}
	over := func() bool { return a.pinned() && !tight() }
	field := func(name, hint, help string, value *ui.Signal[string]) *ui.TextInputElement {
		var in *ui.TextInputElement
		column(s.Gap(8)).Children(func() {
			ui.Show(func() bool { return !tight() }, func() { txt(name, font.Section, tone.Text2).AccessHidden(true) })
			in = exact(pill(name, hint, value))
			in.Placeholder(func() string {
				if tight() {
					return name
				}
				return hint
			})
			in.Style(s.When(tight, s.Height(54), s.PaddingY(2)))
			ui.Show(func() bool { return !tight() }, func() { txt(help, font.Small, tone.Text2) })
		})
		return in.ReturnKey(ui.ReturnGo).OnSubmit(a.startAdd)
	}
	heading := textSize(font.Header)
	a.sub(func() string {
		a.on()
		if tight() {
			if st.err != "" {
				return st.err
			}
			return "Machine"
		}
		return "Type an address"
	}, func() {
		column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingTop(a.stepTop(8)), s.Gap(20), s.When(tight, s.Gap(8), s.PaddingTop(0))).Children(func() {
			field("Address", "192.168.1.20", "Enter a host name or IP address. Add :PORT if SSH uses a different port than 22.", st.addr).Keyboard(ui.KeyboardURL)
			field("User", "me", "Your user name on the machine. Leave this blank for tuios:// addresses.", st.user)
			ui.Show(func() bool { return !over() && !tight() }, problem)
			ui.Show(func() bool { return !a.pinned() }, connect)
			column().Children(func() {
				section("Let this device in", "")
				card(func() {
					column(s.Padding(16), s.Gap(12)).Children(func() {
						txt("Skip this step if you use tuios pair. Otherwise, add this line to ~/.ssh/authorized_keys on the machine.", font.Line, tone.Text2)
						line := keyLine(a.B.DeviceName(), a.B.PublicKey())
						a.codeBox(line, line)
						txt("Then add this to ~/.config/tuios/config.toml there. Run tuios config apply in a terminal outside tuios.", font.Line, tone.Text2)
						table := "[hosts." + a.B.DeviceName() + "]\nallow = [\"list\", \"mail\", \"transcripts\", \"respond\"]"
						a.codeBox(table, table)
					})
				})
				txt("For a machine that runs tuios server --listen, type tuios://HOST:PORT?pin=PIN. Run tuios server pin on the machine to see the pin.", font.Small, tone.Text2).Style(s.Padding(16, 4, 0, 4))
			})
		})
	}, s.FontSize(func() float32 {
		if tight() {
			return min(heading(), 26)
		}
		return heading()
	}))
	a.mainAtEdge(func() {
		column(s.Gap(12)).Children(func() {
			ui.Show(over, problem)
			connect()
		})
	})
}

func keyLine(device, key string) string {
	return "command=\"tuios stdio-proxy --as " + device + "\",restrict " + strings.TrimSpace(key)
}

func (a *App) startAdd() {
	st := &a.add
	addr, user := strings.TrimSpace(st.addr.Peek()), strings.TrimSpace(st.user.Peek())
	if addr == "" || st.busy {
		return
	}
	if isPairLink(addr) {
		a.change(func() {
			a.clearAdd()
			a.startPair(addr, "")
			a.pair.fresh = true
		})
		a.showPair()
		return
	}
	if name, host, ok := strings.Cut(addr, "@"); ok && !strings.Contains(addr, "://") {
		addr = host
		if user == "" {
			user = name
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	gen := 0
	a.change(func() {
		st.gen++
		st.busy, st.err, st.stop = true, "", cancel
		gen = st.gen
	})
	go func() {
		defer cancel()
		name, err := a.B.Add(ctx, addr, user)
		a.later(func() {
			if st.gen != gen {
				return
			}
			st.busy = false
			if err != nil {
				st.err = err.Error()
				a.feel(FeelWrong)
				return
			}
			a.clearAdd()
			here := false
			if r, over := a.peekTop(); over && r.Kind == routeAdd {
				here = true
			}
			if !here {
				a.saved(name)
				return
			}
			a.pair.fresh = true
			a.showPair()
			a.saved(name)
		})
	}()
}

func (a *App) clearAdd() {
	st := &a.add
	st.addr.Set("")
	st.user.Set("")
	st.busy, st.err = false, ""
}

func (a *App) showPair() {
	a.start(a.tab.Peek(), Route{Kind: routePair, Title: "Add a machine"})
}
