// Package desktop bridges guios2 to the OS menu bar, system tray, and native
// notification callbacks behind a testable Platform interface so every wiring
// path is verified headlessly without opening a window, tray icon, or OS alert.
package desktop

import (
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tray"
)

// MenuItem is one clickable item in a desktop menu bar section.
type MenuItem struct {
	ID        string
	Title     string
	Separator bool
	OnClick   func()
}

// MenuSection is one top-level menu in the desktop menu bar.
type MenuSection struct {
	Title string
	Items []MenuItem
}

// MenuSpec is the complete native menu bar structure.
type MenuSpec struct {
	Sections []MenuSection
}

// FindItem returns the first MenuItem matching id.
func (m MenuSpec) FindItem(id string) (MenuItem, bool) {
	for _, sec := range m.Sections {
		for _, it := range sec.Items {
			if it.ID == id {
				return it, true
			}
		}
	}
	return MenuItem{}, false
}

// Platform abstracts OS-level desktop integration (menu bar, system tray, and
// OS notification callbacks). MyGo implements it on a real display; Fake
// implements it for headless tests.
type Platform interface {
	SetMenu(spec MenuSpec)
	AttachTray(ctrl *tray.Controller) error
	OnNotificationClick(fn func(id string))
	OnNotificationAction(fn func(id, action, text string))
}

// BuildMenu constructs the guios2 OS menu bar backed by reg. Every item runs
// its registered action through reg.Run.
func BuildMenu(reg *actions.Registry) MenuSpec {
	run := func(id, title string) func() {
		return func() {
			if reg != nil {
				reg.Run(actions.Entry{ID: id, Title: title})
			}
		}
	}
	item := func(id, fallback string) MenuItem {
		return MenuItem{ID: id, Title: fallback, OnClick: run(id, fallback)}
	}
	sep := MenuItem{Separator: true}
	has := func(id string) bool {
		return reg != nil && reg.Runs(actions.Entry{ID: id})
	}
	sessionItems := []MenuItem{
		item("session.new", "New session"),
		item("session.newWorktree", "New worktree session"),
		item("project.open", "Open folder"),
		sep,
		item("agents.toggle", "Agents"),
		item("session.attention", "Next agent needing you"),
		item("files.toggle", "Files"),
		item("changes.toggle", "Review"),
		item("reply.preview", "Preview"),
		item("fan.compare", "Compare attempts"),
		item("inbox_ship", "Ship changes"),
		sep,
		item("palette.open", "Go to session"),
		item("navigator.open", "Pane navigator"),
		item("scrollback.open", "Scrollback browser"),
	}
	if has("machine.keepAwake") {
		sessionItems = append(sessionItems, sep, item("machine.keepAwake", "Keep machine awake"))
	}
	sessionItems = append(sessionItems, sep, item("session.close", "Close session"))

	viewItems := []MenuItem{
		item("sidebar.toggle", "Toggle sidebar"),
		item("usage.toggle", "Usage monitor"),
	}
	if has("quickTerminal.toggle") {
		viewItems = append(viewItems, item("quickTerminal.toggle", "Quick terminal"))
	}
	viewItems = append(viewItems,
		sep,
		item("workspace.next", "Next workspace"),
		item("workspace.previous", "Previous workspace"),
		item("workspace.new", "New workspace"),
		sep,
		item("learn.tour", "Take a tour"),
		item("help.keys", "Keyboard shortcuts"),
		item("view.celebrate", "Celebrate"),
	)
	return MenuSpec{
		Sections: []MenuSection{
			{
				Title: "guios",
				Items: []MenuItem{
					item("settings.open", "Settings"),
					sep,
					item("app.quit", "Quit guios"),
				},
			},
			{
				Title: "Session",
				Items: sessionItems,
			},
			{
				Title: "Edit",
				Items: []MenuItem{
					item("find.open", "Find"),
					item("find.next", "Find next"),
					item("find.previous", "Find previous"),
					sep,
					item("choose_buffer", "Paste from history"),
				},
			},
			{
				Title: "Pane",
				Items: []MenuItem{
					item("pane.split.right", "Split right"),
					item("pane.split.down", "Split down"),
					item("gui_split_root_right", "Split root right"),
					item("gui_split_root_down", "Split root down"),
					item("pane.browser", "New browser pane"),
					sep,
					item("pane.zoom", "Zoom pane"),
					item("pane.next", "Next pane"),
					item("pane.previous", "Previous pane"),
					item("gui_switcher", "Recent pane"),
					item("swap_left", "Swap left"),
					item("swap_right", "Swap right"),
					sep,
					item("gui_reopen_closed", "Reopen closed pane"),
					item("pane.close", "Close pane"),
				},
			},
			{
				Title: "Layout",
				Items: []MenuItem{
					item("layout.bsp", "BSP"),
					item("layout.master", "Master"),
					item("layout.scrolling", "Scrolling"),
					item("layout.floating", "Floating"),
					sep,
					item("layout.rotate", "Rotate"),
					item("layout.equalize", "Equalize"),
					sep,
					item("layout.save", "Save this layout"),
					item("layout.load", "Saved layouts"),
				},
			},
			{
				Title: "View",
				Items: viewItems,
			},
		},
	}
}

// MyGo is the live Platform implementation backed by mygo.App. Call it only in
// main() after mygo.App.WhenReady; tests use Fake.
type MyGo struct{}

func (MyGo) SetMenu(spec MenuSpec) {
	top := make([]*mygo.MenuItem, 0, len(spec.Sections))
	for _, sec := range spec.Sections {
		items := make([]*mygo.MenuItem, 0, len(sec.Items))
		for _, it := range sec.Items {
			if it.Separator {
				items = append(items, mygo.Separator())
				continue
			}
			click := it.OnClick
			items = append(items, &mygo.MenuItem{
				Label: strings.TrimSpace(it.Title),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if click != nil {
						click()
					}
				},
			})
		}
		top = append(top, &mygo.MenuItem{
			Label:   sec.Title,
			Submenu: items,
		})
	}
	mygo.App.SetMenu(mygo.NewMenu(top))
}

func (MyGo) AttachTray(ctrl *tray.Controller) error {
	if ctrl == nil {
		return nil
	}
	return ctrl.AttachSystemTray()
}

func (MyGo) OnNotificationClick(fn func(id string)) {
	mygo.App.OnNotificationClick(fn)
}

func (MyGo) OnNotificationAction(fn func(id, action, text string)) {
	mygo.App.OnNotificationAction(fn)
}

// Fake is an in-memory Platform for headless testing of OS menu bar, tray
// attachment, and notification callbacks without touching a real display.
type Fake struct {
	Menu         MenuSpec
	TrayAttached bool
	TrayCtrl     *tray.Controller
	clickFn      func(id string)
	actionFn     func(id, action, text string)
}

func (f *Fake) SetMenu(spec MenuSpec) { f.Menu = spec }

func (f *Fake) AttachTray(ctrl *tray.Controller) error {
	f.TrayAttached = ctrl != nil
	f.TrayCtrl = ctrl
	return nil
}

func (f *Fake) OnNotificationClick(fn func(id string)) { f.clickFn = fn }

func (f *Fake) OnNotificationAction(fn func(id, action, text string)) { f.actionFn = fn }

// ClickMenuItem invokes the handler of the menu item matching id.
func (f *Fake) ClickMenuItem(id string) bool {
	it, ok := f.Menu.FindItem(id)
	if !ok || it.OnClick == nil {
		return false
	}
	it.OnClick()
	return true
}

// FireNotificationClick simulates clicking an OS notification banner.
func (f *Fake) FireNotificationClick(id string) {
	if f.clickFn != nil {
		f.clickFn(id)
	}
}

// FireNotificationAction simulates clicking an OS notification button or reply.
func (f *Fake) FireNotificationAction(id, action, text string) {
	if f.actionFn != nil {
		f.actionFn(id, action, text)
	}
}
