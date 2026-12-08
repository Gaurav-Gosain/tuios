package main

import (
	_ "embed"
	"log"
	"runtime"
	"slices"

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
		opts := mygo.TrayOptions{ID: "guios", Icon: icon, IconIsTemplate: template, ToolTip: mygo.App.Name()}
		if runtime.GOOS == "linux" {
			opts.Menu = a.trayMenu()
		}
		t, err := mygo.NewTray(opts)
		if err != nil {
			log.Println("guios: tray:", err)
			return
		}
		a.tray = t
		a.pop.lastTitle, a.pop.lastNeed = "", 0
		if runtime.GOOS != "linux" {
			t.OnClick(a.trayClicked)
			t.OnRightClick(func() {
				if a.pop.win != nil {
					a.pop.win.Hide()
				}
				t.SetMenu(a.trayMenu())
				defer t.SetMenu(nil)
				t.PopUpMenu()
			})
		}
		t.OnAppearanceChange(a.setTrayIcon)
		a.trayChanged()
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
	return mygo.NewMenu(append(a.trayInboxItems(), []*mygo.MenuItem{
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
	}...))
}

func (a *App) trayInboxItems() []*mygo.MenuItem {
	if runtime.GOOS != "linux" {
		return nil
	}
	var out []*mygo.MenuItem
	for _, e := range a.popEntries() {
		if e.group != popNeeds || e.item == nil {
			continue
		}
		if len(out) == 8 {
			break
		}
		e := e
		it := *e.item
		name := it.Name
		if name == "" {
			name = it.Session
		}
		sub := []*mygo.MenuItem{}
		if it.RequestID != "" && len(it.Risk) == 0 && slices.Contains(it.Options, "once") {
			sub = append(sub, &mygo.MenuItem{Label: locales.NoteAllow(), Click: func(*mygo.MenuItem, *mygo.Window) { a.update(func() { a.popAnswer(e, "once") }) }})
		}
		if it.RequestID != "" && slices.Contains(it.Options, "deny") {
			sub = append(sub, &mygo.MenuItem{Label: locales.NoteDeny(), Click: func(*mygo.MenuItem, *mygo.Window) { a.update(func() { a.popAnswer(e, "deny") }) }})
		}
		sub = append(sub, &mygo.MenuItem{Label: locales.NoteOpen(), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.update(func() {
				a.showWindow()
				a.goToAgent(e.agent)
			})
		}})
		title, _ := popTitle(it)
		out = append(out, &mygo.MenuItem{Label: name + ": " + ckClipMiddle(title, 48), Submenu: sub})
	}
	if len(out) > 0 {
		out = append(out, &mygo.MenuItem{Label: locales.PopOpenInbox(), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.update(func() {
				a.showWindow()
				if !a.ck.open {
					a.toggleCockpit()
				}
			})
		}}, mygo.Separator())
	}
	return out
}

func (a *App) showWindow() {
	if a.win == nil {
		return
	}
	if !a.winOpen {
		a.openWindow()
	}
	if qaHidden {
		return
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	present(a.win)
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
