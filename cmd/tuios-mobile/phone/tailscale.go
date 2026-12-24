package phone

import (
	"cmp"
	"context"
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const routeTailscale routeKind = 200

// Tailnet is the Tailscale node inside the app. Each method is safe on any
// goroutine. After a change of State the backend asks for a redraw.
type Tailnet interface {
	State() TailnetState
	// SignIn starts the node and shows the page to sign in at.
	SignIn()
	// ShowPage shows the page to sign in at again.
	ShowPage()
	// Cancel ends a sign-in that waits.
	Cancel()
	// SignOut takes this device out of the tailnet.
	SignOut(ctx context.Context) error
	// Machines lists the machines of the tailnet.
	Machines(ctx context.Context) ([]TailnetMachine, error)
}

// TailnetPhase is how far the node is.
type TailnetPhase int

// The phases.
const (
	TailnetOff TailnetPhase = iota
	TailnetStarting
	TailnetSignIn
	TailnetApproval
	TailnetOn
)

// TailnetState is the node, for the screen.
type TailnetState struct {
	Phase TailnetPhase
	// Asked is set while a sign-in that the person began waits, and Page when
	// there is a page for it.
	Asked, Page bool
	// Account is who signed in, and Name this device in the tailnet.
	Account, Name string
	// Expires is when Tailscale asks for a new sign-in. Zero is never.
	Expires time.Time
	// Expired is set when the sign-in ended by itself.
	Expired bool
	// Problem is why the node did not start.
	Problem string
}

// TailnetMachine is a machine of the tailnet.
type TailnetMachine struct {
	Name, Host string
	// Online is whether it is in the tailnet now, and Tuios whether a tuios
	// server answers there.
	Online, Tuios bool
	// Known is the name of the machine in this app, or empty.
	Known string
}

const (
	expiresSoon  = 7 * 24 * time.Hour
	machinesWait = 20 * time.Second
	signOutWait  = 15 * time.Second
	dayOfYear    = "2\xc2\xa0January"
)

func (a *App) tailscaleWay() (name, line string, open func(), ok bool) {
	if a.Hooks.Tailnet == nil {
		return "", "", nil, false
	}
	open = func() { a.Open(Route{Kind: routeTailscale, Title: "Tailscale"}, false) }
	switch st := a.Hooks.Tailnet.State(); {
	case st.Phase == TailnetOn:
		return "Find it with Tailscale", "Signed in as " + st.Account, open, true
	case st.Expired:
		return "Sign in with Tailscale", "The sign-in of this device ended", open, true
	}
	return "Sign in with Tailscale", "Finds your machines for you", open, true
}

func (a *App) tailscaleName() string {
	a.on()
	name, _, _, _ := a.tailscaleWay()
	return name
}

func (a *App) tailscaleLine() string {
	a.on()
	_, words, _, _ := a.tailscaleWay()
	return words
}

func (a *App) tailnetWarning(m Machine) string {
	if a.Hooks.Tailnet == nil || !m.Inside {
		return ""
	}
	return a.endsSoon(a.Hooks.Tailnet.State())
}

func (a *App) endsSoon(st TailnetState) string {
	if st.Phase != TailnetOn || st.Expires.IsZero() || st.Expires.Sub(a.now()) > expiresSoon {
		return ""
	}
	return "The Tailscale sign-in of this device ends on " + st.Expires.Local().Format(dayOfYear) + "."
}

type tailnetFace int

const (
	faceOff tailnetFace = iota
	faceEnded
	faceStarting
	faceSignIn
	faceApproval
	faceOn
)

func faceOf(st TailnetState) tailnetFace {
	switch st.Phase {
	case TailnetStarting:
		return faceStarting
	case TailnetSignIn:
		if st.Expired && !st.Asked {
			return faceEnded
		}
		return faceSignIn
	case TailnetApproval:
		return faceApproval
	case TailnetOn:
		return faceOn
	}
	return faceOff
}

func (a *App) tailscalePage() {
	node := a.Hooks.Tailnet
	if node == nil {
		a.sub(fixed("Tailscale"), func() { txt("This build has no Tailscale.", font.Body, tone.Text2) })
		return
	}
	state := func() TailnetState {
		a.on()
		return node.State()
	}
	a.sub(fixed("Tailscale"), func() {
		column(s.Width(s.Fill), s.MaxWidth(600), s.PaddingTop(8), s.Gap(16)).Children(func() {
			ui.DynamicOn(func() tailnetFace { return faceOf(state()) }, func(now tailnetFace) {
				switch now {
				case faceStarting:
					a.tailnetStep("Connecting to Tailscale", "This takes a few seconds.")
				case faceSignIn:
					a.tailnetStep("Sign in on the page of Tailscale", "The page opens in your browser. Come back here when you are done.")
					ui.Show(func() bool { return state().Page }, func() {
						button("Open the page again", lookMain, node.ShowPage)
					}, func() {
						txt("Getting the page.", font.Line, tone.Text2)
					})
					button("Cancel", lookQuiet, node.Cancel)
				case faceApproval:
					a.tailnetStep("An admin must approve this device", "Your tailnet asks for that. This page goes on by itself after the approval.")
					button("Cancel", lookQuiet, node.Cancel)
				case faceOn:
					a.tailnetMachines(node, state)
				default:
					if now == faceEnded {
						a.tailnetStep("The sign-in ended", "Sign in again to reach your machines through Tailscale. The machines in this app stay.")
					} else {
						a.tailnetStep("Reach your machines from anywhere", "Tailscale connects your own machines over the internet. After the sign-in this app finds them.")
					}
					ui.Show(func() bool { return state().Problem != "" }, func() {
						txt(func() string { return "Tailscale did not start: " + state().Problem }, font.Line, tone.Err)
					})
					button("Sign in with Tailscale", lookMain, node.SignIn)
					txt("This device needs no VPN for it. If you use the Tailscale app, leave it on.", font.Line, tone.Text2).Style(s.Padding(4, 4, 0, 4))
				}
			})
		})
	})
}

func (a *App) tailnetStep(title, words string) {
	column(s.Gap(6), s.PaddingBottom(8)).Children(func() {
		txt(title, font.Sheet, tone.Text).Role(ui.RoleHeading)
		txt(words, font.Body, tone.Text2)
	})
}

type tailnetRow struct {
	TailnetMachine
	First bool
}

var tailnetGroups = []struct {
	name string
	has  func(TailnetMachine) bool
}{
	{"Ready to connect", func(m TailnetMachine) bool { return m.Known == "" && m.Online && m.Tuios }},
	{"In this app", func(m TailnetMachine) bool { return m.Known != "" }},
	{"No tuios server found", func(m TailnetMachine) bool { return m.Known == "" && m.Online && !m.Tuios }},
	{"Not on Tailscale now", func(m TailnetMachine) bool { return m.Known == "" && !m.Online }},
}

func (a *App) tailnetMachines(node Tailnet, state func() TailnetState) {
	var (
		list    = ui.NewSignalFunc([]TailnetMachine(nil), slices.Equal)
		looking = ui.NewSignal(false)
		problem = ui.NewSignal("")
		pick    = ui.NewSignal(TailnetMachine{})
		picked  = ui.NewSignal(false)
	)
	look := func() {
		if looking.Peek() {
			return
		}
		looking.Set(true)
		problem.Set("")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), machinesWait)
			defer cancel()
			found, err := node.Machines(ctx)
			a.later(func() {
				looking.Set(false)
				if err != nil {
					problem.Set("The list of machines did not load. Look again.")
					return
				}
				list.Set(found)
			})
		}()
	}
	ui.Current().Post(look)

	txt(func() string { return "Signed in as " + cmp.Or(state().Account, state().Name) }, font.Body, tone.Text2)
	ends := func() string { return a.endsSoon(state()) }
	ui.Show(func() bool { return ends() != "" }, func() {
		txt(ends, font.Line, tone.Text2)
	})
	ui.Show(func() bool { return problem.Get() != "" }, func() { txt(problem, font.Line, tone.Err) })
	ui.Show(func() bool { return len(list.Get()) == 0 && problem.Get() == "" }, func() {
		txt(func() string {
			if looking.Get() {
				return "Looking for your machines."
			}
			return "No other machine is in this tailnet. Sign in to Tailscale on your computer too."
		}, font.Body, tone.Text2).Style(s.PaddingY(16))
	})
	column().Children(func() {
		for _, g := range tailnetGroups {
			rows := ui.NewMemoFunc(func() []tailnetRow {
				var out []tailnetRow
				for _, m := range list.Get() {
					if g.has(m) {
						out = append(out, tailnetRow{m, len(out) == 0})
					}
				}
				return out
			}, slices.Equal)
			ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
				section(g.name, "")
				card(func() {
					ui.For(rows, func(r tailnetRow) string { return r.Host }, func(r tailnetRow) {
						it := item{Icon: "laptop", Name: fixed(r.Name), First: r.First, Tap: func() {
							if r.Known != "" {
								a.Open(Route{Kind: routeMachine, Machine: r.Known, Title: r.Known}, false)
								return
							}
							pick.Set(r.TailnetMachine)
							picked.Set(true)
						}}
						if r.Known != "" && r.Known != r.Name {
							it.Line = fixed("As " + r.Known)
						}
						it.show()
					})
				})
			})
		}
	})
	button(func() string {
		if looking.Get() {
			return "Looking"
		}
		return "Look again"
	}, lookPlain, look).Disabled(looking.Get)
	button("Sign out", lookQuiet, func() {
		a.askSure("Sign out of Tailscale?", "This device leaves your tailnet. The machines stay in this app. It reaches them only on the same network, or through the Tailscale app.", "Sign out", func() { a.leaveTailnet(node) })
	})

	a.sheet(picked, "Connect a machine", 0.68, func() {
		txt(func() string {
			m := pick.Get()
			if !m.Online {
				return m.Name + " is off, or Tailscale does not run on it. Start it first."
			}
			return "Let this device in on " + m.Name + ". You do this once."
		}, font.Body, tone.Text2)
		card(func() {
			column(s.Padding(20), s.Gap(20)).Children(func() {
				pairStep("1", func() {
					txt(func() string { return "Open a terminal on " + pick.Get().Name + "." }, font.Body, tone.Text)
				})
				pairStep("2", func() {
					txt("Type this. It shows a code.", font.Body, tone.Text)
					ui.Box().Style(s.Radius(12), s.Background(tone.Well), s.Padding(12, 16)).Children(func() {
						mono("tuios pair", font.Body, tone.Text)
					})
				})
				pairStep("3", func() { txt("Scan the code with this device.", font.Body, tone.Text) })
			})
		})
		ui.Show(func() bool { return !pick.Get().Tuios }, func() {
			txt("No tuios there yet? Get it from tuios.dev.", font.Line, tone.Text2)
		})
		button("Scan the code", lookMain, func() {
			picked.Set(false)
			a.Open(Route{Kind: routePair, Title: "Add a machine"}, false)
		})
	})
}

func (a *App) leaveTailnet(node Tailnet) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), signOutWait)
		defer cancel()
		if err := node.SignOut(ctx); err != nil {
			a.later(func() { a.Toast("Signed out here. Remove this device in Tailscale too.") })
		}
	}()
}
