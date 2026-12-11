package main

import (
	_ "embed"
	"log"
	"runtime"
	"slices"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/updater"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

//go:embed icons/tray-template.png
var trayTemplate []byte

//go:embed icons/tray.png
var trayColor []byte

type trayIcon interface {
	SetTitle(title string)
	SetIcon(png []byte, template bool) error
	SetMenu(m *mygo.Menu)
	Dark() bool
	Bounds() mygo.Rectangle
	Destroy()
}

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

const (
	trayInboxShown = 8
	trayInboxSlots = 2 * trayInboxShown
)

type trayInbox struct {
	slots     [trayInboxSlots]traySlot
	openInbox *mygo.MenuItem
	sep       *mygo.MenuItem
	listed    bool
	gen       uint64
}

type traySlot struct {
	item, allow, deny *mygo.MenuItem
	key               string
	label             string
	freed             uint64
	canAllow, canDeny bool
}

func (s *traySlot) show(label string, allow, deny bool) {
	if label != s.label {
		s.label = label
		s.item.SetLabel(label)
	}
	if allow != s.canAllow {
		s.canAllow = allow
		s.allow.SetVisible(allow)
	}
	if deny != s.canDeny {
		s.canDeny = deny
		s.deny.SetVisible(deny)
	}
}

func trayOffers(it daemonclient.AttentionItem, decision string) bool {
	if it.RequestID == "" || !slices.Contains(it.Options, decision) {
		return false
	}
	return decision == "deny" || len(it.Risk) == 0
}

func (a *App) trayInboxItems() []*mygo.MenuItem {
	if runtime.GOOS != "linux" {
		return nil
	}
	ti := &a.pop.tray
	*ti = trayInbox{}
	var out []*mygo.MenuItem
	for i := range ti.slots {
		s := &ti.slots[i]
		s.allow = &mygo.MenuItem{Label: locales.NoteAllow(), Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.trayClick(s, "once")) }}
		s.deny = &mygo.MenuItem{Label: locales.NoteDeny(), Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.trayClick(s, "deny")) }}
		open := &mygo.MenuItem{Label: locales.NoteOpen(), Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.trayClick(s, "")) }}
		s.item = &mygo.MenuItem{Hidden: true, Submenu: []*mygo.MenuItem{s.allow, s.deny, open}}
		out = append(out, s.item)
	}
	ti.openInbox = &mygo.MenuItem{Label: locales.PopOpenInbox(), Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) {
		a.update(func() {
			a.showWindow()
			if !a.ck.open {
				a.toggleCockpit()
			}
		})
	}}
	ti.sep = mygo.Separator()
	ti.sep.Hidden = true
	return append(out, ti.openInbox, ti.sep)
}

func (a *App) trayClick(s *traySlot, decision string) func() {
	key := s.key
	return func() {
		e, ok := a.trayTarget(key, decision)
		if decision == "" {
			a.showWindow()
			if ok {
				a.goToAgent(e.agent)
			}
			return
		}
		if !ok {
			return
		}
		if trayAnswer != nil {
			trayAnswer(a, e, decision)
			return
		}
		a.popAnswer(e, decision)
	}
}

var trayAnswer func(a *App, e popEntry, decision string)

func (a *App) trayTarget(key, decision string) (popEntry, bool) {
	if key == "" {
		return popEntry{}, false
	}
	for _, e := range a.popEntries() {
		if e.key != key || e.group != popNeeds || e.item == nil {
			continue
		}
		if decision != "" && !trayOffers(*e.item, decision) {
			return popEntry{}, false
		}
		it := *e.item
		e.item = &it
		return e, true
	}
	return popEntry{}, false
}

func (a *App) syncTrayInbox() {
	ti := &a.pop.tray
	if ti.openInbox == nil {
		return
	}
	ti.gen++
	want := map[string]popEntry{}
	var order []string
	for _, e := range a.popEntries() {
		if e.group != popNeeds || e.item == nil {
			continue
		}
		if len(order) == trayInboxShown {
			break
		}
		want[e.key] = e
		order = append(order, e.key)
	}
	held := map[string]bool{}
	for i := range ti.slots {
		s := &ti.slots[i]
		if s.key == "" {
			continue
		}
		if _, ok := want[s.key]; ok {
			held[s.key] = true
			continue
		}
		s.key, s.freed = "", ti.gen
		s.item.SetVisible(false)
	}
	for _, key := range order {
		if held[key] {
			continue
		}
		free := -1
		for i := range ti.slots {
			s := &ti.slots[i]
			if s.key == "" && (free < 0 || s.freed < ti.slots[free].freed) {
				free = i
			}
		}
		if free < 0 {
			continue
		}
		s := &ti.slots[free]
		s.key = key
		s.item.SetVisible(true)
	}
	for i := range ti.slots {
		s := &ti.slots[i]
		if s.key == "" {
			continue
		}
		it := *want[s.key].item
		name := it.Name
		if name == "" {
			name = it.Session
		}
		title, _ := popTitle(it)
		s.show(name+": "+ckClipMiddle(title, 48), trayOffers(it, "once"), trayOffers(it, "deny"))
	}
	if listed := len(order) > 0; listed != ti.listed {
		ti.listed = listed
		ti.openInbox.SetVisible(listed)
		ti.sep.SetVisible(listed)
	}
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
