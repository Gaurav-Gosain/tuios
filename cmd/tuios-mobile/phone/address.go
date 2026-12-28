package phone

import (
	"context"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// addState is the address that the person types. It stays while they look at
// another page, and after a try that failed.
type addState struct {
	addr, user *ui.Signal[string]
	busy       bool
	err        string
	stop       context.CancelFunc
	gen        int
}

// pairAt opens the page to connect to addr, which something else than the
// person found.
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
	tight := tightOver()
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
			}, lookMain, a.startAdd).Disabled(func() bool { return busy() || empty() })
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
	a.sub(fixed("Type an address"), func() {
		column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingTop(a.stepTop(8)), s.Gap(20)).Children(func() {
			exact(form("Address", "192.168.1.20", "A name or an IP address. Add :PORT when SSH does not use port 22.", st.addr)).
				Keyboard(ui.KeyboardURL).ReturnKey(ui.ReturnGo).OnSubmit(a.startAdd)
			exact(form("User", "me", "Your user name on the machine. An address that starts with tuios:// needs no user.", st.user)).
				ReturnKey(ui.ReturnGo).OnSubmit(a.startAdd)
			ui.Show(func() bool { return !over() }, problem)
			ui.Show(func() bool { return !a.pinned() }, connect)
			column().Children(func() {
				section("Let this device in", "")
				card(func() {
					column(s.Padding(16, 18, 18, 18), s.Gap(12)).Children(func() {
						txt("tuios pair does this for you. To do it by hand, add this line to ~/.ssh/authorized_keys on the machine.", font.Line, tone.Text2)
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
	})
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

// startAdd connects to the address that the person typed. A link of tuios pair
// in its place starts the pairing.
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

// showPair shows the page to add a machine over the main screen in use, with
// nothing between them.
func (a *App) showPair() {
	a.start(a.tab.Peek(), Route{Kind: routePair, Title: "Add a machine"})
}
