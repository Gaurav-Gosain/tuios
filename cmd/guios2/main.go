// guios2 is the desktop app of tuios rebuilt on MyGo 1.0: a client of the
// tuios daemon that shows its sessions and their panes in one window. It
// lives beside guios until it replaces it.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/browser"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/inbox"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/navigator"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/transfers"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func main() {
	proto.IsDev = mygo.IsDev
	if err := serverscope.ApplyEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "guios2: %v.\n", err)
		os.Exit(1)
	}
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("guios2", client.Version)
		return
	}
	if tuios := findTuios(); tuios != "" {
		cli.Tuios = tuios
		client.StartDaemon = func() error { return startDaemon(tuios) }
	}
	mygo.App.SetName("guios2")
	if runtime.GOOS == "linux" && os.Getenv("MYGO_GPU") == "" {
		os.Setenv("MYGO_GPU", "0")
	}
	if runtime.GOOS == "linux" && os.Getenv("MYGO_TEXT_GAMMA") == "" {
		os.Setenv("MYGO_TEXT_GAMMA", "2.2")
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	pr := prefs.Load()
	mygo.Theme.SetSource(mygo.ThemeSource(pr.Settings.Peek().Appearance))
	st := store.New(nil)
	hm := hosts.NewModel()
	tm := transfers.NewModel()
	var uiCtx *ui.Context
	notify := func(text string) {
		if uiCtx != nil {
			uiCtx.Toast(text)
		}
	}
	var ch *chrome
	ag := agents.New("", func(fn func()) {
		if uiCtx != nil {
			uiCtx.Post(fn)
		}
	})
	ag.Notify = notify
	ag.OnNew = func() {
		if ch != nil {
			ch.spawn.Show()
		}
	}
	sb := sidebar.New(st, sidebar.Options{
		Search:            func() { ch.palette.Show() },
		Inbox:             func() { ag.Open.Set(true) },
		InboxCount:        ag.NeedsCount,
		Agents:            func() { ag.Open.Set(!ag.Open.Peek()) },
		AgentsOpen:        ag.Open,
		ShowWorkspaceMaps: true,
		Settings:          func(page string) { ch.prefs.Open(page) },
		Notify:            func(text string) { ch.notify(text) },
		Hosts:             hm,
		Transfers:         tm,
		Sections:          ui.NewMemo(func() string { return pr.Settings.Get().RailSections }),
		Custom:            ui.NewMemo(func() config.SidebarCustomConfig { return pr.Settings.Get().RailCustom }),
		Dock: func() config.DockConfig {
			if pr.Settings.Get().DockCells {
				return pr.Dock.Get()
			}
			return config.DockConfig{}
		},
	})
	sh := shell.New(st, shell.Options{
		Sidebar:      sb.View,
		Empty:        func() { ch.start.Screen() },
		Workspaces:   func(st *store.Store) { workspaces.Control(st, workspaces.Options{MovePane: st.MovePane}) },
		ModeActive:   ag.Open.Get,
		ModeTopBar:   func() { ag.TopBar(st) },
		ModeView:     ag.View,
		StageActions: true,
	})
	nv := navigator.New(st, navigator.Options{})
	cfg, err := config.LoadUserConfig()
	if err != nil {
		log.Printf("guios2: %v", err)
	}
	var panes *term.Panes
	router := keys.New(cfg, keys.Options{Send: func(id string, b []byte) { panes.Send(id, b) }, Notify: notify})
	keys.StoreActions(router, st)
	panes = term.NewPanes(client.Local{}, pr.Settings.Peek(), router)
	panes.Gone = func(id string) bool { return st.Pane(id) == nil }
	router.Handle(func(a keys.Action) {
		sess := st.Session(st.Selected.Peek())
		if p := st.Pane(a.Pane); p != nil {
			sess = st.Session(p.Session)
		}
		if sess == nil {
			return
		}
		switch a.Name {
		case "toggle_multifocus_active":
			if id := sess.Focus.Peek(); id != "" {
				panes.ToggleMultifocus(sess.ID, id)
			}
		case "toggle_multifocus_all":
			panes.MultifocusAll(sess.ID, sess.Panes.Peek())
		default:
			panes.ClearMultifocus()
		}
	}, "toggle_multifocus_active", "toggle_multifocus_all", "clear_multifocus")
	panes.Hooks.Notify = notify
	panes.Hooks.Dialect = func(id string) pastequote.Dialect {
		if p := st.Pane(id); p != nil {
			d := p.Data.Peek()
			return d.PasteDialect(runtime.GOOS)
		}
		return pastequote.DialectFor(runtime.GOOS, "")
	}
	panes.Hooks.PasteBuffer = func(id string) {
		p := st.Pane(id)
		if p == nil {
			return
		}
		c := ui.Current()
		st.PasteBuffer(p.Session, id, func(err error) {
			if err != nil {
				c.Post(func() { notify(locales.KeysNoBuffer()) })
			}
		})
	}
	panes.Hooks.Capture = func(id string, done func([]byte, error)) {
		p := st.Pane(id)
		if p == nil {
			done(nil, nil)
			return
		}
		c := ui.Current()
		st.Capture(p.Session, id, 200, 20000, func(raw json.RawMessage, err error) {
			c.Post(func() { done(raw, err) })
		})
	}
	ib := inbox.New(func(fn func()) { uiCtx.Post(fn) })
	ib.Notify = notify
	st.Listen(ib.Event)
	panes.Hooks.Inbox = ib
	panes.Hooks.Buffer = func(id, text string) {
		if p := st.Pane(id); p != nil {
			st.SetBuffer(p.Session, text)
		}
	}
	panes.Actions(router, func() string {
		if s := st.Session(st.Selected.Peek()); s != nil {
			return s.Focus.Peek()
		}
		return ""
	})
	slot.Register(slot.Terminal, panes.Slot)
	ch = newChrome(st, sh, pr, cfg)
	ch.reg.Handle(func() { ag.Open.Set(!ag.Open.Peek()) }, "agents.toggle")
	routeEntries(ch.reg, router, st)
	var win *mygo.Window
	slot.Register(slot.Browser, browser.Slot(browser.SlotOptions{Window: func() *mygo.Window { return win }, Settings: pr.Settings}))
	mygo.App.OnSecondInstance(func([]string, string) {
		if win != nil {
			win.Show()
			win.Focus()
		}
	})
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:         "guios",
			Width:         1440,
			Height:        900,
			MinWidth:      640,
			MinHeight:     400,
			TitleBarStyle: mygo.TitleBarHidden,
			Content: ui.View(func() {
				pr.Apply()
				menu.Apply()
				ui.Watch(func() [2]string {
					l, d := pr.ThemeIDs()
					return [2]string{l, d}
				}, func(ids, _ [2]string) { panes.SetThemes(term.Themes(ids[0], ids[1])) })
				sh.View()
				nv.View()
				keys.Card(router)
				ch.View()
				uiCtx = ui.Current()
				connect(uiCtx, st, hm, tm, ib, ag)
			}),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func connect(c *ui.Context, st *store.Store, hm *hosts.Model, tm *transfers.Model, ib *inbox.Inbox, ag *agents.Controller) {
	go func() {
		wait := time.Second
		for {
			cl, err := client.Connect(false)
			if err != nil {
				c.Post(func() { st.Conn.Set(store.Conn{Phase: store.Lost, Err: err.Error()}) })
				time.Sleep(wait)
				wait = min(wait*2, 30*time.Second)
				continue
			}
			wait = time.Second
			cl.OnEvent(func(m proto.Message) { c.Post(func() { st.Event(m) }) })
			sock, _ := session.GetSocketPath()
			c.Post(func() {
				st.SetCommander(cl)
				st.Conn.Set(store.Conn{Phase: store.Connected})
				hm.Attach(c, cl)
				tm.Attach(c, cl)
				ib.SetSource(cl)
				if sock != "" {
					ag.AttachLocal(sock)
				}
			})
			cl.Go("subscribe", nil, nil)
			cl.WatchHosts(hm.Refresh)
			cl.WatchTransfers(tm.Refresh)
			<-cl.Done()
			c.Post(func() {
				st.SetCommander(nil)
				st.Conn.Set(store.Conn{Phase: store.Lost})
				hm.Detach()
				tm.Detach()
				ib.SetSource(nil)
				ag.Close()
			})
			time.Sleep(wait)
		}
	}()
}

func findTuios() string {
	if p := os.Getenv("GUIOS_TUIOS"); p != "" {
		return p
	}
	if p, err := exec.LookPath("tuios"); err == nil {
		return p
	}
	return ""
}

func startDaemon(tuios string) error {
	if err := session.CheckSocketEnv(); err != nil {
		return err
	}
	if running, err := session.DaemonAvailable(); err != nil {
		return err
	} else if running {
		return nil
	}
	out, err := exec.Command(tuios, "start-server").CombinedOutput()
	if err != nil && !session.IsDaemonRunning() {
		return fmt.Errorf("the tuios daemon did not start: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func routeEntries(reg *actions.Registry, router *keys.Router, st *store.Store) {
	for _, e := range actions.Catalog() {
		if e.Action == "" {
			continue
		}
		if reg.Runs(e) {
			if !router.Handles(e.Action) {
				router.Handle(func(keys.Action) { reg.Run(e) }, e.Action)
			}
			continue
		}
		if !router.Handles(e.Action) {
			continue
		}
		reg.Handle(func() {
			pane := ""
			if s := st.Session(st.Selected.Peek()); s != nil {
				pane = s.Focus.Peek()
			}
			router.Do(e.Action, pane)
		}, e.ID)
	}
}
