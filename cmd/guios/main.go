// guios is the desktop app of tuios. It is a client of the tuios daemon:
// it shows the daemon's sessions, panes and agents in one window, and starts
// the daemon when none runs, so quitting guios leaves the panes running.
//
// It started as a fork of kero; NOTICE says what came from where.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/updater/native"
	"github.com/Gaurav-Gosain/mygo/ui"
	"golang.org/x/term"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/clilink"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func buildVersion() string {
	if client.Version != "guios" {
		return client.Version
	}
	if v := mygo.App.Version(); v != "" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if info.Main.Sum != "" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			return info.Main.Version
		}
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && s.Value != "" {
				return "dev " + s.Value
			}
		}
	}
	return "dev (commit unavailable)"
}

func main() {
	proto.IsDev = mygo.IsDev
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("guios", buildVersion())
		return
	}
	tuios, err := findTuios(os.Getenv("GUIOS_TUIOS"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "guios:", err)
		os.Exit(1)
	}
	cli.Tuios = tuios
	client.StartDaemon = func() error { return ensureDaemon(tuios) }
	if len(os.Args) == 1 && term.IsTerminal(int(os.Stdin.Fd())) {
		if exe, err := os.Executable(); err == nil {
			if real, err := filepath.EvalSymlinks(exe); err == nil {
				if i := strings.Index(real, ".app/Contents/MacOS/"); i >= 0 {
					if exec.Command("/usr/bin/open", real[:i+4]).Run() == nil {
						return
					}
				}
				if bin := filepath.Dir(real); runtime.GOOS == "windows" && strings.EqualFold(bin, filepath.Join(proto.Dir(), "bin")) {
					if app := clilink.Target(bin); app != "" && exec.Command(app).Start() == nil {
						return
					}
				}
			}
		}
	}
	runApp()
}

func runApp() {
	servePprof()
	if os.Getenv(envvars.PaneID) != "" {
		for _, k := range []string{envvars.Session, envvars.PaneID, envvars.WindowID} {
			os.Unsetenv(k)
		}
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.Use(native.Plugin)
	a := newApp()
	loadFonts()
	mygo.Theme.SetSource(mygo.ThemeSource(a.set.Appearance))
	mygo.App.SetLocale(localeTag(a.set.Language))
	a.loadKeys()
	mygo.App.SetMenu(a.menu())
	mygo.App.OnLocaleChanged(func(string) {
		a.update(func() {
			mygo.App.SetMenu(a.menu())
			if a.setWin != nil {
				a.setWin.SetTitle(locales.SettingsTitle())
			}
			if a.tray != nil {
				a.tray.SetMenu(a.trayMenu())
				a.syncTrayInbox()
			}
		})
	})
	mygo.App.OnSecondInstance(func([]string, string) { a.showWindow() })
	mygo.App.OnDidBecomeActive(func() {
		mygo.ClearNotifications()
		a.update(func() { a.active = true; a.reportView() })
	})
	mygo.App.OnDidResignActive(func() {
		a.update(func() { a.active = false; a.reportView() })
	})
	mygo.App.OnActivate(func(hasVisible bool) {
		if !hasVisible {
			a.showWindow()
		}
	})
	mygo.App.OnWindowAllClosed(a.lastWindowClosed)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.stopAllForwards()
		a.savePrefs()
		a.backupOnQuit()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.stopDockCells()
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	if runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(activationPolicy(a.set))
	}
	mygo.App.WhenReady(func() {
		a.openWindow()
		if onNewApp != nil {
			onNewApp(a)
		}
		a.applyTray()
		a.migrateShortcuts()
		a.applyGlobalShortcuts()
		a.connect()
		a.syncHosts()
		go a.watchConfig()
		a.followTuiosTheme()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *App) openWindow() {
	a.win = mygo.NewWindow(framed(mygo.WindowOptions{
		Title:     "guios",
		Width:     1180,
		Height:    760,
		MinWidth:  560,
		MinHeight: 360,
		StateKey:  "main",
		Vibrancy:  vibrancyFor(a.set),
		Content:   ui.View(a.view),
	}))
	a.winOpen = true
	a.updateTitle()
	a.win.OnFocus(func() {
		a.update(func() {
			a.focused = true
			a.reportView()
			a.loadKeys()
			if h := a.selectedHost(); h != nil && h.cl != nil && a.selected != "" {
				go h.cl.FocusIn(a.selected)
			}
		})
	})
	a.win.OnBlur(func() {
		a.update(func() {
			a.focused = false
			a.reportView()
			if a.tk.live() {
				a.tk.disarm()
				a.focusTerminal()
			}
		})
	})
	a.win.OnClosed(a.windowClosed)
	if a.cfgWatch == nil {
		a.followTuiosConfig()
	}
}

func (a *App) newSessionIn(h *host, dir string) { a.create(h, proto.CreateParams{Dir: dir}, "") }
