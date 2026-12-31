// Package desktop bridges guios2 to the OS menu bar, system tray, and native
// notification callbacks behind a testable Platform interface so every wiring
// path is verified headlessly without opening a window, tray icon, or OS alert.
package desktop

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tray"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// MenuItem is one clickable item or cascading submenu in a desktop menu bar
// section.
type MenuItem struct {
	ID        string
	Title     string
	Separator bool
	OnClick   func()
	Submenu   []MenuItem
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

// FindItem returns the first MenuItem matching id across top-level sections
// and nested submenus.
func (m MenuSpec) FindItem(id string) (MenuItem, bool) {
	for _, sec := range m.Sections {
		if it, ok := findInItems(sec.Items, id); ok {
			return it, true
		}
	}
	return MenuItem{}, false
}

func findInItems(items []MenuItem, id string) (MenuItem, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
		if len(it.Submenu) > 0 {
			if sub, ok := findInItems(it.Submenu, id); ok {
				return sub, true
			}
		}
	}
	return MenuItem{}, false
}

// Walk invokes fn for every non-separator leaf item across all sections and
// submenus.
func (m MenuSpec) Walk(fn func(section string, it MenuItem)) {
	var walk func(sec string, items []MenuItem)
	walk = func(sec string, items []MenuItem) {
		for _, it := range items {
			if it.Separator {
				continue
			}
			if len(it.Submenu) > 0 {
				walk(sec+" / "+it.Title, it.Submenu)
				continue
			}
			fn(sec, it)
		}
	}
	for _, sec := range m.Sections {
		walk(sec.Title, sec.Items)
	}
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

// BuildMenu constructs the guios2 OS menu bar backed by reg in clear top-level
// menus and grouped submenus. Each item has the name the palette gives it,
// runs its registered action through reg.Run, and is left out when nothing
// runs it. The menu of the focused window is called Pane, because a desktop
// has a Window menu of its own.
func BuildMenu(reg *actions.Registry) MenuSpec {
	named := func(id, title string) MenuItem {
		return MenuItem{ID: id, Title: title, OnClick: func() {
			if reg != nil {
				reg.Run(actions.Entry{ID: id, Title: title})
			}
		}}
	}
	item := func(id string) MenuItem { return named(id, actions.TitleOf(id)) }
	num := func(prefix string, n int) MenuItem {
		return named(prefix+strconv.Itoa(n), "Workspace "+strconv.Itoa(n))
	}
	group := func(title string, items ...MenuItem) MenuItem {
		return MenuItem{Title: title, Submenu: items}
	}
	sep := MenuItem{Separator: true}
	has := func(id string) bool {
		return reg != nil && reg.Runs(actions.Entry{ID: id})
	}

	sessionItems := []MenuItem{
		item("session.new"),
		item("session.newHome"),
		item("session.newWorktree"),
		item("project.open"),
		item("host.add"),
		sep,
		item("palette.open"),
		item("navigator.open"),
		item("scrollback.open"),
		item("conversation.resume"),
		sep,
		item("agents.toggle"),
		item("agents.new"),
		item("session.attention"),
		item("files.toggle"),
		item("changes.toggle"),
		item("reply.preview"),
		item("preview.toggle"),
		item("fan.compare"),
		item("inbox_ship"),
		group("Agent tools",
			item("reply.mention"),
			item("agents.artifacts"),
			item("popup.close"),
		),
		sep,
		group("This session",
			item("session.next"),
			item("session.previous"),
			sep,
			item("session.rename"),
			item("session.color"),
			item("session.space"),
			item("space.rename"),
		),
	}
	machineGroup := []MenuItem{item("machine.forwards")}
	if has("machine.keepAwake") {
		machineGroup = append([]MenuItem{item("machine.keepAwake")}, machineGroup...)
	}
	sessionItems = append(sessionItems, sep)
	sessionItems = append(sessionItems, machineGroup...)
	sessionItems = append(sessionItems,
		sep,
		item("pane.restart"),
		item("session.close"),
	)

	wsSwitch := make([]MenuItem, 0, 9)
	wsMove := make([]MenuItem, 0, 9)
	wsSend := make([]MenuItem, 0, 9)
	for n := 1; n <= 9; n++ {
		wsSwitch = append(wsSwitch, num("workspace.", n))
		wsMove = append(wsMove, num("pane.workspace.", n))
		wsSend = append(wsSend, num("send_to_workspace_", n))
	}

	viewItems := []MenuItem{
		item("sidebar.toggle"),
		item("rightSidebar.toggle"),
		item("usage.toggle"),
	}
	if has("quickTerminal.toggle") {
		viewItems = append(viewItems, item("quickTerminal.toggle"))
	}
	viewItems = append(viewItems,
		sep,
		group("Text size",
			item("text.bigger"),
			item("text.smaller"),
			item("text.reset"),
		),
		group("Theme",
			item("theme.pick"),
			item("theme.edit"),
		),
		sep,
		item("learn.tour"),
		item("learn.tutor"),
		item("help.keys"),
		item("view.celebrate"),
	)

	spec := MenuSpec{
		Sections: []MenuSection{
			{
				Title: "guios",
				Items: []MenuItem{
					item("settings.open"),
					item("cli.install"),
					sep,
					item("app.quit"),
					item("app.quitAll"),
				},
			},
			{
				Title: "Session",
				Items: sessionItems,
			},
			{
				Title: "Edit",
				Items: []MenuItem{
					item("gui_copy"),
					item("gui_paste"),
					item("choose_buffer"),
					item("gui_copy_mode"),
					sep,
					item("find.open"),
					item("find.next"),
					item("find.previous"),
				},
			},
			{
				Title: "Pane",
				Items: []MenuItem{
					item("pane.new"),
					item("pane.split.right"),
					item("pane.split.down"),
					item("gui_split_root_right"),
					item("gui_split_root_down"),
					item("pane.browser"),
					item("browser.address"),
					sep,
					item("pane.zoom"),
					item("pane.color"),
					item("gui_pane_picker"),
					item("toggle_multifocus_active"),
					sep,
					item("pane.next"),
					item("pane.previous"),
					item("gui_switcher"),
					item("gui_switcher_back"),
					group("Focus",
						item("pane.left"),
						item("pane.right"),
						item("pane.up"),
						item("pane.down"),
					),
					group("Swap",
						item("swap_left"),
						item("swap_right"),
						item("swap_up"),
						item("swap_down"),
					),
					group("Resize",
						item("gui_resize_left"),
						item("gui_resize_right"),
						item("gui_resize_up"),
						item("gui_resize_down"),
					),
					group("Stack",
						item("pane.stack.with"),
						item("pane.stack.next"),
						item("pane.stack.previous"),
						item("pane.unstack"),
					),
					sep,
					item("gui_reopen_closed"),
					item("pane.close"),
				},
			},
			{
				Title: "Layout",
				Items: []MenuItem{
					item("layout.bsp"),
					item("layout.master"),
					item("layout.scrolling"),
					item("layout.floating"),
					item("layout.next"),
					item("layout.tiling"),
					sep,
					item("layout.rotate"),
					item("layout.equalize"),
					item("layout.float"),
					sep,
					item("layout.save"),
					item("layout.load"),
					sep,
					group("Master",
						item("layout.master.position"),
						item("layout.master.add"),
						item("layout.master.remove"),
						item("layout.master.swap"),
						item("layout.master.focus"),
					),
					group("Scrolling",
						item("layout.scroll.width"),
						item("layout.scroll.max"),
						item("layout.scroll.consume"),
						item("layout.scroll.expel"),
						item("layout.scroll.moveLeft"),
						item("layout.scroll.moveRight"),
					),
					group("Snap",
						item("layout.snap.left"),
						item("layout.snap.right"),
						item("layout.snap.full"),
						item("layout.snap.unsnap"),
					),
				},
			},
			{
				Title: "Workspace",
				Items: []MenuItem{
					item("workspace.next"),
					item("workspace.previous"),
					item("workspace.new"),
					sep,
					group("Switch to workspace", wsSwitch...),
					group("Move window to workspace", wsMove...),
					group("Send window to workspace", wsSend...),
				},
			},
			{
				Title: "View",
				Items: viewItems,
			},
		},
	}
	if reg != nil {
		for i := range spec.Sections {
			spec.Sections[i].Items = wired(reg, spec.Sections[i].Items)
		}
	}
	return spec
}

func wired(reg *actions.Registry, items []MenuItem) []MenuItem {
	var out []MenuItem
	for _, it := range items {
		switch {
		case it.Separator:
			if len(out) == 0 || out[len(out)-1].Separator {
				continue
			}
		case it.Submenu != nil:
			if it.Submenu = wired(reg, it.Submenu); len(it.Submenu) == 0 {
				continue
			}
		case !reg.Runs(actions.Entry{ID: it.ID}):
			continue
		}
		out = append(out, it)
	}
	if n := len(out); n > 0 && out[n-1].Separator {
		out = out[:n-1]
	}
	return out
}

// MyGo is the live Platform implementation backed by mygo.App. Call it only in
// main() after mygo.App.WhenReady; tests use Fake.
type MyGo struct {
	Main    *mygo.Window
	Config  func() *config.UserConfig
	HasPane func() bool
}

func toMyGoItems(src []MenuItem) []*mygo.MenuItem {
	items := make([]*mygo.MenuItem, 0, len(src))
	for _, it := range src {
		if it.Separator {
			items = append(items, mygo.Separator())
			continue
		}
		if len(it.Submenu) > 0 {
			items = append(items, &mygo.MenuItem{
				Label:   strings.TrimSpace(it.Title),
				Submenu: toMyGoItems(it.Submenu),
			})
			continue
		}
		click := it.OnClick
		items = append(items, &mygo.MenuItem{
			ID:    it.ID,
			Label: strings.TrimSpace(it.Title),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if click != nil {
					click()
				}
			},
		})
	}
	return items
}

func (m MyGo) SetMenu(spec MenuSpec) {
	if runtime.GOOS == "darwin" {
		mygo.App.SetMenu(m.macMenu(spec))
		return
	}
	top := make([]*mygo.MenuItem, 0, len(spec.Sections))
	for _, sec := range spec.Sections {
		top = append(top, &mygo.MenuItem{
			Label:   sec.Title,
			Submenu: toMyGoItems(sec.Items),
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

// FireNotificationClick simulates clicking an OS notification.
func (f *Fake) FireNotificationClick(id string) {
	if f.clickFn != nil {
		f.clickFn(id)
	}
}

// FireNotificationAction simulates clicking an action button on an OS notification.
func (f *Fake) FireNotificationAction(id, action, text string) {
	if f.actionFn != nil {
		f.actionFn(id, action, text)
	}
}
