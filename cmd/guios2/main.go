// guios2 is the desktop app of tuios rebuilt on MyGo 1.0: a client of the
// tuios daemon that shows its sessions and their panes in one window. It
// lives beside guios until it replaces it.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func main() {
	proto.IsDev = mygo.IsDev
	if runtime.GOOS == "darwin" {
		if exe, err := os.Executable(); err == nil && bundledTuios(exe) != "" {
			prepareBundle(exe)
		}
	}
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
	set := pr.Settings.Peek()
	if len(set.Shortcuts) > 0 {
		if err := settings.MigrateShortcuts(&set); err != nil {
			log.Printf("guios: Could not import shortcuts. Check the configuration files. %v", err)
		} else {
			pr.Settings.Set(set)
		}
	}
	mygo.Theme.SetSource(mygo.ThemeSource(pr.Settings.Peek().Appearance))
	a := newApp(appOptions{Prefs: pr})
	a.st.Remember(filepath.Join(proto.Dir(), serverscope.Name(), "selection.json"))
	retryCh := make(chan struct{}, 1)
	a.retryConnect = func() {
		a.st.Conn.Set(store.Conn{Phase: store.Connecting})
		select {
		case retryCh <- struct{}{}:
		default:
		}
	}
	mygo.App.OnSecondInstance(func([]string, string) { a.showMain() })
	mygo.App.WhenReady(func() {
		opts := mygo.WindowOptions{
			Title:          "guios",
			Width:          1440,
			Height:         900,
			MinWidth:       640,
			MinHeight:      400,
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: theme.TopBar,
			Content: ui.View(func() {
				a.pr.Apply()
				menu.Apply()
				a.View()
				c := ui.Current()
				connect(c, a, retryCh)
				if runtime.GOOS == "darwin" {
					ui.Watch(func() string { return pr.Settings.Get().AppIcon }, func(_, prev string) {
						if prev != "" {
							c.Post(func() { a.applyTray(desktop.MyGo{}) })
						}
					})
					ui.Watch(func() bool { return pr.Settings.Get().TrayCounts }, func(_, _ bool) {
						c.Post(a.trayCtrl.RefreshCount)
					})
				}
				c.Post(func() {
					platform := desktop.MyGo{
						Main:   a.win,
						Config: func() *config.UserConfig { return a.cfg },
						HasPane: func() bool {
							s := a.st.Session(a.st.Selected.Peek())
							return s != nil && s.Focus.Peek() != ""
						},
					}
					a.InstallDesktop(platform)
					a.ch.refreshMenu = func() { platform.SetMenu(desktop.BuildMenu(a.ch.reg)) }
				})
			}),
		}
		if runtime.GOOS == "darwin" {
			opts.StateKey = "main"
		}
		a.win = mygo.NewWindow(opts)
		if runtime.GOOS == "darwin" {
			a.win.OnClose(hideOnClose(a.win.Hide))
			a.ch.refreshQuick()
			mygo.App.OnActivate(func(visible bool) {
				if !visible || !a.win.IsVisible() {
					a.showMain()
				}
			})
			mygo.Power.OnResume(func() {
				a.hm.Refresh()
				a.tm.Refresh()
				if a.keepAwakeSupported() {
					a.getKeepAwake(nil)
				}
			})
		}
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "guios2: %v\n", err)
		os.Exit(1)
	}
}

func hideOnClose(hide func()) func(*mygo.CloseEvent) {
	return func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			hide()
		}
	}
}

func (a *app) showMain() {
	if a.win == nil {
		return
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	a.win.Focus()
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

func prepareBundle(exe string) {
	proto.IsDev = func() bool { return false }
	for key, value := range map[string]string{
		"PATH":            "/usr/bin:/bin:/usr/sbin:/sbin",
		"SHELL":           "/bin/zsh",
		"LANG":            "en_US.UTF-8",
		"MYGO_GHOSTTY_VT": filepath.Join(filepath.Dir(exe), "..", "Resources", "libghostty-vt.dylib"),
	} {
		if os.Getenv(key) == "" {
			os.Setenv(key, value)
		}
	}
}

func findTuios() string {
	if p := os.Getenv("GUIOS_TUIOS"); p != "" {
		return p
	}
	if runtime.GOOS == "darwin" {
		if exe, err := os.Executable(); err == nil {
			if p := bundledTuios(exe); p != "" {
				return p
			}
		}
	}
	if p, err := exec.LookPath("tuios"); err == nil {
		return p
	}
	return ""
}

func bundledTuios(exe string) string {
	dir := filepath.Dir(exe)
	if filepath.Base(dir) != "MacOS" || filepath.Base(filepath.Dir(dir)) != "Contents" {
		return ""
	}
	p := filepath.Join(dir, "tuios")
	if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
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
		names := e.Names()
		run := ""
		for _, n := range names {
			if reg.Runs(actions.Entry{ID: n}) {
				run = n
				break
			}
		}
		if run != "" {
			for _, n := range names {
				if !strings.Contains(n, ".") && !router.Handles(n) {
					router.Handle(func(keys.Action) { reg.Run(actions.Entry{ID: run}) }, n)
				}
			}
		} else if i := slices.IndexFunc(names, router.Handles); i >= 0 {
			run = names[i]
			reg.Handle(func() {
				pane := ""
				if s := st.Session(st.Selected.Peek()); s != nil {
					pane = s.Focus.Peek()
				}
				router.Do(run, pane)
			}, run)
		} else {
			continue
		}
		for _, n := range names {
			if n != run && !reg.Runs(actions.Entry{ID: n}) {
				reg.Handle(func() { reg.Run(actions.Entry{ID: run}) }, n)
			}
		}
	}
	for id := range reg.IDs() {
		if !strings.Contains(id, ".") && !router.Handles(id) {
			router.Handle(func(keys.Action) { reg.Run(actions.Entry{ID: id}) }, id)
		}
	}
}
