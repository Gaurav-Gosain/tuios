package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func fileManager() string {
	switch runtime.GOOS {
	case "darwin":
		return locales.FileManagerFinder()
	case "windows":
		return locales.FileManagerExplorer()
	}
	return locales.FileManagerFiles()
}

var openLog = os.Getenv("GUIOS_OPEN_LOG")

func loggedOpen(kind, target string) bool {
	if openLog == "" {
		return false
	}
	f, err := os.OpenFile(openLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = fmt.Fprintf(f, "%s %s\n", kind, target)
		_ = f.Close()
	}
	return true
}

func (a *App) openPath(path string) {
	if loggedOpen("path", path) {
		return
	}
	if err := mygo.Shell.OpenPath(path); err != nil {
		a.toast(locales.ToastOpenFailed(err.Error()))
	}
}

func (a *App) openExternal(url string) {
	if loggedOpen("url", url) {
		return
	}
	if err := mygo.Shell.OpenExternal(url); err != nil {
		a.toast(locales.ToastOpenFailed(err.Error()))
	}
}

func revealPath(path string) {
	if loggedOpen("reveal", path) {
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

func (a *App) openTextFile(path string) {
	cmd := exec.Command("xdg-open", path)
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", "-t", path)
	case "windows":
		cmd = exec.Command("notepad.exe", path)
	}
	if err := cmd.Start(); err != nil {
		a.toast(locales.ToastOpenFailed(err.Error()))
		return
	}
	go func() { _ = cmd.Wait() }()
}

var ownControls = runtime.GOOS != "darwin"

func framed(o mygo.WindowOptions) mygo.WindowOptions {
	o = inspectable(o)
	if ownControls {
		o.TitleBarStyle = mygo.TitleBarHidden
		o.HideWindowButtons = true
		o.AutoHideMenuBar = true
		return o
	}
	o.TitleBarStyle = mygo.TitleBarHiddenInset
	o.TitleBarHeight = topBar
	o.TrafficLightPosition = &mygo.Point{X: 18, Y: barMid - 7}
	return o
}

var (
	minimizeIcon = icon(`<path d="M3.5 8h9"/>`)
	maximizeIcon = icon(`<rect x="3.5" y="3.5" width="9" height="9" rx="1.5"/>`)
	restoreIcon  = icon(`<rect x="3.5" y="5.5" width="7" height="7" rx="1.2"/><path d="M5.5 3.5h5.5a1.5 1.5 0 0 1 1.5 1.5v5.5"/>`)
)

var (
	deskButtons     atomic.Pointer[[]string]
	deskButtonsOnce sync.Once
)

func desktopButtons() []string {
	deskButtonsOnce.Do(func() {
		read := func() {
			b := mygo.Theme.WindowButtons()
			all := slices.Concat(b.Start, b.End)
			deskButtons.Store(&all)
		}
		read()
		mygo.Theme.OnUpdated(read)
	})
	return *deskButtons.Load()
}

func controlsW() float32 {
	if !ownControls {
		return 0
	}
	n := float32(len(desktopButtons()))
	if n == 0 {
		return 0
	}
	return n*28 + (n-1)*2
}

func windowControls(c *ui.Context, pal *palette, w *mygo.Window) {
	if !ownControls || w == nil || controlsW() == 0 {
		return
	}
	ui.Row(c.Key("window-controls")).Gap(2).AlignItems(ui.Center).Shrink(0).Margin(0, 0, 0, 6).Children(func() {
		controlButtons(c, pal, w)
	})
}

func (a *App) mainControls(c *ui.Context, pal *palette, edge float32) {
	if !ownControls || a.win == nil || controlsW() == 0 {
		return
	}
	ui.Row(c.Key("main-controls")).Absolute().Right(edge + 10).Top(barMid - 13).Gap(2).AlignItems(ui.Center).DragWindow().Children(func() {
		controlButtons(c, pal, a.win)
	})
}

func (a *App) controlsRoom(c *ui.Context, gap float32) {
	if !ownControls || a.win == nil || controlsW() == 0 {
		return
	}
	w := max(controlsW()+6+gap-a.side.barW, 0)
	ui.Box(c.Key("controls-room")).Width(w).Shrink(0).Margin(0, 0, 0, -gap)
}

func underControls(card ui.Element, w float32) bool {
	if !ownControls || controlsW() == 0 {
		return false
	}
	x, y, in := card.PointerPosition()
	return in && y < headerH && x >= w-(controlsW()+10)
}

func controlButtons(c *ui.Context, pal *palette, w *mygo.Window) {
	for _, name := range desktopButtons() {
		switch name {
		case "minimize":
			iconButton(c, "minimize", minimizeIcon, locales.WindowMinimize(), pal, w.Minimize)
		case "maximize":
			maximizeButton(c, pal, w)
		case "close":
			b := ui.ButtonBase(c.Key("close-window")).Size(28, 26).Radius(6).Center().TextColor(pal.textMuted).Label(locales.CommonClose()).Tooltip(locales.CommonClose())
			if b.Hovered() || b.Pressed() {
				b.Background(pal.danger).TextColor(ui.RGB(255, 255, 255))
			}
			b.Children(func() { ui.Icon(c, closeIcon).Size(16, 16) })
			if b.Clicked() {
				w.Close()
			}
		}
	}
}

func maximizeButton(c *ui.Context, pal *palette, w *mygo.Window) {
	maximized := w.IsMaximized()
	label, svg := locales.WindowMaximize(), maximizeIcon
	if maximized {
		label, svg = locales.WindowRestore(), restoreIcon
	}
	m := ui.ButtonBase(c.Key("maximize")).Size(28, 26).Radius(6).Center().TextColor(pal.textMuted).Label(label).MaximizeButton()
	if m.Pressed() {
		m.Background(pal.rowHover.Alpha(0.12))
	} else if m.Hovered() {
		m.Background(pal.rowHover).TextColor(pal.text)
	}
	m.Children(func() { ui.Icon(c, svg).Size(16, 16) })
	if m.Clicked() {
		if maximized {
			w.Unmaximize()
		} else {
			w.Maximize()
		}
	}
}

var inspectorWanted = os.Getenv("GUIOS_INSPECTOR") == "1"

func inspectable(o mygo.WindowOptions) mygo.WindowOptions {
	o.Page.DevTools = mygo.DevToolsDisabled
	if inspectorWanted {
		o.Page.DevTools = mygo.DevToolsAuto
	}
	return qaPlace(o)
}

var qaPlace = func(o mygo.WindowOptions) mygo.WindowOptions { return o }

var qaHidden bool

func present(w *mygo.Window) {
	if qaHidden {
		return
	}
	w.Show()
	w.Focus()
}

func focusWindow(w *mygo.Window) {
	if qaHidden {
		return
	}
	w.Focus()
}
