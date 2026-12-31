// guios2 is the desktop app of tuios rebuilt on MyGo 1.0: a client of the
// tuios daemon that shows its sessions and their panes in one window. It
// lives beside guios until it replaces it.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/desktop"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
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
	a := newApp(appOptions{Prefs: pr})
	retryCh := make(chan struct{}, 1)
	a.retryConnect = func() {
		a.st.Conn.Set(store.Conn{Phase: store.Connecting})
		select {
		case retryCh <- struct{}{}:
		default:
		}
	}
	mygo.App.OnSecondInstance(func([]string, string) {
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
	})
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:         "guios",
			Width:         1440,
			Height:        900,
			MinWidth:      640,
			MinHeight:     400,
			TitleBarStyle: mygo.TitleBarHidden,
			Content: ui.View(func() {
				a.pr.Apply()
				menu.Apply()
				a.View()
				c := ui.Current()
				connect(c, a, retryCh)
				c.Post(func() { a.InstallDesktop(desktop.MyGo{}) })
			}),
		})
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "guios2: %v\n", err)
		os.Exit(1)
	}
}

func connect(c *ui.Context, a *app, retry <-chan struct{}) {
	go func() {
		wait := time.Second
		for {
			cl, err := client.Connect(false)
			if err != nil {
				c.Post(func() { a.st.Conn.Set(store.Conn{Phase: store.Lost, Err: err.Error()}) })
				t := time.NewTimer(wait)
				select {
				case <-t.C:
					wait = min(wait*2, 30*time.Second)
				case <-retry:
					t.Stop()
					wait = time.Second
				}
				continue
			}
			wait = time.Second
			cl.OnEvent(func(m proto.Message) { c.Post(func() { a.st.Event(m) }) })
			sock, _ := session.GetSocketPath()
			c.Post(func() { a.Attach(c, cl, sock) })
			cl.Go("subscribe", nil, nil)
			cl.WatchHosts(a.hm.Refresh)
			cl.WatchTransfers(a.tm.Refresh)
			<-cl.Done()
			c.Post(func() { a.Detach() })
			t := time.NewTimer(wait)
			select {
			case <-t.C:
			case <-retry:
				t.Stop()
			}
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
	for id := range reg.IDs() {
		if !strings.Contains(id, ".") && !router.Handles(id) {
			router.Handle(func(keys.Action) { reg.Run(actions.Entry{ID: id}) }, id)
		}
	}
}
