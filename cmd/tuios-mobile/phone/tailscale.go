package phone

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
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
	// Asked is set while a sign-in that the person began at Since waits.
	Asked bool
	Since time.Time
	// Page is the address to sign in at, or empty while there is none.
	Page string
	// Account is who signed in, and Name this device in the tailnet.
	Account, Name string
	// Expires is when Tailscale asks for a new sign-in. Zero is never.
	Expires time.Time
	// Expired is set when the sign-in ended by itself.
	Expired bool
	// Problem is why the node did not start, or why Tailscale refused the
	// sign-in.
	Problem string
}

// TailnetMachine is a machine of the tailnet.
type TailnetMachine struct {
	Name, Host string
	// Online is whether it is in the tailnet now, and Tuios whether a tuios
	// server answers there.
	Online, Tuios bool
	// Seen is when an offline machine was there last. Zero is not known.
	Seen time.Time
	// Known is the name of the machine in this app, or empty.
	Known string
}

const (
	expiresSoon  = 7 * 24 * time.Hour
	machinesWait = 20 * time.Second
	signOutWait  = 15 * time.Second
	noAnswer     = 15 * time.Second
	dayOfYear    = "2\xc2\xa0January"
)

// OpenTailscale shows the page of the Tailscale node.
func (a *App) OpenTailscale() { a.Open(Route{Kind: routeTailscale, Title: "Tailscale"}, false) }

func (a *App) tailscaleWay() (name, line string, open func(), ok bool) {
	if a.Hooks.Tailnet == nil {
		return "", "", nil, false
	}
	open = a.OpenTailscale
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
	faceRefused
	faceApproval
	faceOn
)

func faceOf(st TailnetState) tailnetFace {
	switch st.Phase {
	case TailnetStarting:
		return faceStarting
	case TailnetSignIn:
		switch {
		case st.Problem != "":
			return faceRefused
		case st.Expired && !st.Asked:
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
		ui.DynamicOn(func() tailnetFace { return faceOf(state()) }, func(now tailnetFace) {
			if now == faceOn {
				column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingTop(8), s.Gap(16)).Children(func() { a.tailnetMachines(node, state) })
				return
			}
			size := ui.Current().Size()
			column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.Gap(16), s.PaddingTop(func() float32 {
				if a.wide() {
					return size.Get().Height * 0.14
				}
				return 8
			})).Children(func() { a.tailnetSteps(node, state, now) })
		})
	})
}

func (a *App) tailnetSteps(node Tailnet, state func() TailnetState, now tailnetFace) {
	switch now {
	case faceStarting:
		waited := a.waited(func() time.Time { return time.Time{} })
		a.tailnetStep(func() string {
			if waited() > noAnswer {
				return "Tailscale does not answer"
			}
			return "Connecting to Tailscale"
		}, func() string {
			if waited() > noAnswer {
				return "Check that this device is on the internet. The app keeps trying."
			}
			return "This takes a few seconds."
		})
	case faceSignIn:
		waited := a.waited(func() time.Time { return state().Since })
		hasPage := func() bool { return state().Page != "" }
		lost := func() bool { return !hasPage() && waited() > noAnswer }
		a.tailnetStep(func() string {
			if lost() {
				return "Tailscale does not answer"
			}
			return "Sign in on the page of Tailscale"
		}, func() string {
			if lost() {
				return "Check that this device is on the internet. The app keeps trying."
			}
			return "The page opens in your browser. Come back here when you are done."
		})
		txt(func() string {
			past := minutes(waited())
			if hasPage() {
				return "Waiting for the sign-in " + past
			}
			return "Waiting for the page " + past
		}, font.Line, tone.Text2)
		ui.Show(hasPage, func() {
			column(s.Gap(10)).Children(func() {
				button("Open the page again", lookMain, node.ShowPage)
				button("Copy the link", lookPlain, func() { a.copy(node.State().Page) })
			})
		})
		button("Cancel", lookQuiet, node.Cancel)
	case faceRefused:
		a.tailnetStep(fixed("Tailscale refused the sign-in"), func() string { return "It says: " + strings.TrimSuffix(state().Problem, ".") + "." })
		button("Try again", lookMain, node.SignIn)
		button("Cancel", lookQuiet, node.Cancel)
	case faceApproval:
		a.tailnetStep(fixed("An admin must approve this device"), fixed("Your Tailscale account asks for that. This page goes on by itself after the approval."))
		button("Cancel", lookQuiet, node.Cancel)
	default:
		if now == faceEnded {
			a.tailnetStep(fixed("The sign-in ended"), fixed("Sign in again to reach your machines through Tailscale. The machines in this app stay."))
		} else {
			a.tailnetStep(fixed("Reach your machines from anywhere"), fixed("Tailscale connects your own machines over the internet. After the sign-in this app finds them."))
		}
		ui.Show(func() bool { return state().Problem != "" }, func() {
			txt(func() string { return "Tailscale did not start: " + state().Problem }, font.Line, tone.Err)
		})
		button("Sign in with Tailscale", lookMain, node.SignIn)
		txt("You do not need the Tailscale app.", font.Line, tone.Text2).Style(s.Padding(4, 4, 0, 4))
	}
}

func (a *App) waited(since func() time.Time) func() time.Duration {
	start := a.now()
	now := ui.NewSignalFunc(start, time.Time.Equal)
	c := ui.Current()
	var cancel, next func()
	next = func() {
		now.Set(a.now())
		cancel = c.After(time.Second, next)
	}
	cancel = c.After(time.Second, next)
	ui.OnCleanup(func() { cancel() })
	return func() time.Duration { return now.Get().Sub(cmp.Or(since(), start)) }
}

func minutes(d time.Duration) string {
	whole := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", whole/60, whole%60)
}

func (a *App) tailnetStep(title, words func() string) {
	column(s.Gap(6), s.PaddingBottom(8)).Children(func() {
		txt(title, font.Sheet, tone.Text).Role(ui.RoleHeading)
		txt(words, font.Body, tone.Text2)
	})
}

type tailnetRow struct {
	TailnetMachine
	Line  string
	First bool
}

func (m TailnetMachine) ready() bool { return m.Known == "" && m.Online && m.Tuios }

func (a *App) tailnetLine(m TailnetMachine) string {
	switch {
	case m.Known != "" && m.Known != m.Name:
		return "In this app as " + m.Known
	case m.Known != "":
		return "In this app"
	case m.ready():
		return "Tap to connect"
	case m.Online:
		return "tuios does not answer there yet"
	}
	return seenWords(a.now(), m.Seen)
}

func seenWords(now, seen time.Time) string {
	day := func(t time.Time) string { return t.In(now.Location()).Format(time.DateOnly) }
	switch {
	case seen.IsZero():
		return "Not on Tailscale now"
	case day(seen) == day(now):
		return "Last seen today"
	case day(seen) == day(now.AddDate(0, 0, -1)):
		return "Last seen yesterday"
	}
	return "Last seen on " + seen.In(now.Location()).Format(dayOfYear)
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
			return "No other machine is on your Tailscale. Sign in to Tailscale on your computer too."
		}, font.Body, tone.Text2).Style(s.PaddingY(16))
	})
	column().Children(func() {
		for _, name := range []string{"Ready to connect", "Other machines"} {
			ready := name == "Ready to connect"
			rows := ui.NewMemoFunc(func() []tailnetRow {
				var out []tailnetRow
				for _, m := range list.Get() {
					if m.ready() == ready {
						out = append(out, tailnetRow{m, a.tailnetLine(m), len(out) == 0})
					}
				}
				return out
			}, slices.Equal)
			ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
				section(name, "")
				card(func() {
					ui.For(rows, func(r tailnetRow) string { return fmt.Sprint(r.Host, r.Line, r.First) }, func(r tailnetRow) {
						it := item{Icon: "laptop", Name: fixed(r.Name), Line: fixed(r.Line), First: r.First, Tap: func() {
							if r.Known != "" {
								a.Open(Route{Kind: routeMachine, Machine: r.Known, Title: r.Known}, false)
								return
							}
							pick.Set(r.TailnetMachine)
							picked.Set(true)
						}}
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
		a.askSure("Sign out of Tailscale?", "This device leaves Tailscale. Your machines stay in this app. They answer only on the same network.", "Sign out", func() { a.leaveTailnet(node) })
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
