package main

import (
	_ "embed"
	"log"
	"runtime"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/updater"

	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

//go:embed icons/tray-template.png
var trayTemplate []byte

//go:embed icons/tray.png
var trayColor []byte

func showsTray(s settings.Settings) bool {
	return runtime.GOOS != "darwin" || s.AppIcon != "dock"
}

func activationPolicy(s settings.Settings) mygo.ActivationPolicy {
	if s.AppIcon == "menubar" {
		return mygo.ActivationPolicyAccessory
	}
	return mygo.ActivationPolicyRegular
}

func (a *App) changeAppIcon() {
	if runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(activationPolicy(a.set))
		mygo.App.Focus()
	}
	a.applyTray()
}

func (a *App) applyTray() {
	switch show := showsTray(a.set); {
	case show && a.tray == nil:
		icon, template := trayColor, false
		if runtime.GOOS == "darwin" {
			icon, template = trayTemplate, true
		}
		t, err := mygo.NewTray(mygo.TrayOptions{ID: "guios", Icon: icon, IconIsTemplate: template, ToolTip: mygo.App.Name(), Menu: a.trayMenu()})
		if err != nil {
			log.Println("kero: tray:", err)
			return
		}
		t.OnClick(a.showWindow)
		a.tray = t
	case !show && a.tray != nil:
		a.tray.Destroy()
		a.tray = nil
	}
}

func (a *App) trayMenu() *mygo.Menu {
	check := updater.MenuItem()
	click := check.Click
	check.Click = func(it *mygo.MenuItem, w *mygo.Window) {
		mygo.App.Focus()
		click(it, w)
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: locales.TrayOpen(mygo.App.Name()), Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow() }},
		{Label: actionTitle(quickAction), Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.showQuick) }},
		mygo.Separator(),
		{Label: actionTitle("settings.open"), Click: func(*mygo.MenuItem, *mygo.Window) {
			mygo.App.Focus()
			a.update(func() { a.openSettings("") })
		}},
		check,
		mygo.Separator(),
		{Label: locales.MenuQuitApp(mygo.App.Name()), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

func (a *App) showWindow() {
	if a.win == nil {
		return
	}
	if !a.winOpen {
		a.openWindow()
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	a.win.Focus()
	mygo.App.Focus()
}

func (a *App) windowClosed() {
	a.winOpen, a.focused = false, false
	for id := range a.terms {
		a.dropTerm(id)
	}
	for id := range a.webs {
		a.dropWeb(id)
	}
	a.reportView()
}

func (a *App) lastWindowClosed() {
	if a.tray == nil {
		mygo.App.Quit()
	}
}
