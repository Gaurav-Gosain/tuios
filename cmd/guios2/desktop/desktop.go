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
// menus and grouped submenus. Every leaf item runs its registered action
// through reg.Run.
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
	group := func(title string, items ...MenuItem) MenuItem {
		return MenuItem{Title: title, Submenu: items}
	}
	sep := MenuItem{Separator: true}
	has := func(id string) bool {
		return reg != nil && reg.Runs(actions.Entry{ID: id})
	}

	sessionItems := []MenuItem{
		item("session.new", "New session"),
		item("session.newHome", "New session in home"),
		item("session.newWorktree", "New worktree session"),
		item("project.open", "Open folder"),
		item("host.add", "Add machine"),
		sep,
		item("palette.open", "Go to session"),
		item("navigator.open", "Pane navigator"),
		item("scrollback.open", "Scrollback browser"),
		item("conversation.resume", "Resume conversation"),
		sep,
		item("agents.toggle", "Agents"),
		item("agents.new", "New agent"),
		item("session.attention", "Next agent needing you"),
		item("files.toggle", "Files"),
		item("changes.toggle", "Review"),
		item("reply.preview", "Preview"),
		item("preview.toggle", "Web preview"),
		item("fan.compare", "Compare attempts"),
		item("inbox_ship", "Ship changes"),
		group("Agent tools",
			item("reply.mention", "Mention file in reply"),
			item("agents.artifacts", "Artifacts"),
			item("popup.close", "Close popup"),
		),
		sep,
		group("Manage session",
			item("session.next", "Next session"),
			item("session.previous", "Previous session"),
			sep,
			item("session.rename", "Rename session"),
			item("session.color", "Session color"),
			item("session.space", "Move to project"),
			item("space.rename", "Rename project"),
		),
	}
	machineGroup := []MenuItem{item("machine.forwards", "Port forwards")}
	if has("machine.keepAwake") {
		machineGroup = append([]MenuItem{item("machine.keepAwake", "Keep machine awake")}, machineGroup...)
	}
	sessionItems = append(sessionItems, sep)
	sessionItems = append(sessionItems, machineGroup...)
	sessionItems = append(sessionItems,
		sep,
		item("pane.restart", "Restart pane"),
		item("session.close", "Close session"),
	)

	wsSwitch := make([]MenuItem, 0, 9)
	wsMove := make([]MenuItem, 0, 9)
	wsSend := make([]MenuItem, 0, 9)
	for n := 1; n <= 9; n++ {
		num := strconv.Itoa(n)
		wsSwitch = append(wsSwitch, item("workspace."+num, "Workspace "+num))
		wsMove = append(wsMove, item("pane.workspace."+num, "Workspace "+num))
		wsSend = append(wsSend, item("send_to_workspace_"+num, "Workspace "+num))
	}

	viewItems := []MenuItem{
		item("sidebar.toggle", "Toggle sidebar"),
		item("rightSidebar.toggle", "Toggle right sidebar"),
		item("usage.toggle", "Usage monitor"),
	}
	if has("quickTerminal.toggle") {
		viewItems = append(viewItems, item("quickTerminal.toggle", "Quick terminal"))
	}
	viewItems = append(viewItems,
		sep,
		group("Text size",
			item("text.bigger", "Bigger text"),
			item("text.smaller", "Smaller text"),
			item("text.reset", "Default text size"),
		),
		group("Theme",
			item("theme.pick", "Choose a theme"),
			item("theme.edit", "Edit theme"),
		),
		sep,
		item("learn.tour", "Take a tour"),
		item("learn.tutor", "Practice shortcuts"),
		item("help.keys", "Keyboard shortcuts"),
		item("view.celebrate", "Celebrate"),
	)

	return MenuSpec{
		Sections: []MenuSection{
			{
				Title: "guios",
				Items: []MenuItem{
					item("settings.open", "Settings"),
					item("cli.install", "Install command line tool"),
					sep,
					item("app.quit", "Quit guios"),
					item("app.quitAll", "End all sessions and quit"),
				},
			},
			{
				Title: "Session",
				Items: sessionItems,
			},
			{
				Title: "Edit",
				Items: []MenuItem{
					item("gui_copy", "Copy"),
					item("gui_paste", "Paste"),
					item("choose_buffer", "Paste from history"),
					item("gui_copy_mode", "Copy mode"),
					sep,
					item("find.open", "Find"),
					item("find.next", "Find next"),
					item("find.previous", "Find previous"),
				},
			},
			{
				Title: "Pane",
				Items: []MenuItem{
					item("pane.new", "New pane"),
					item("pane.split.right", "Split right"),
					item("pane.split.down", "Split down"),
					item("gui_split_root_right", "Split root right"),
					item("gui_split_root_down", "Split root down"),
					item("pane.browser", "New browser pane"),
					item("browser.address", "Open location"),
					sep,
					item("pane.zoom", "Zoom pane"),
					item("pane.color", "Pane color"),
					item("gui_pane_picker", "Show pane numbers"),
					item("toggle_multifocus_active", "Toggle multifocus"),
					sep,
					item("pane.next", "Next pane"),
					item("pane.previous", "Previous pane"),
					item("gui_switcher", "Recent pane"),
					item("gui_switcher_back", "Previous recent pane"),
					group("Focus",
						item("pane.left", "Focus left"),
						item("pane.right", "Focus right"),
						item("pane.up", "Focus up"),
						item("pane.down", "Focus down"),
					),
					group("Swap",
						item("swap_left", "Swap left"),
						item("swap_right", "Swap right"),
						item("swap_up", "Swap up"),
						item("swap_down", "Swap down"),
					),
					group("Resize",
						item("gui_resize_left", "Resize left"),
						item("gui_resize_right", "Resize right"),
						item("gui_resize_up", "Resize up"),
						item("gui_resize_down", "Resize down"),
					),
					group("Stack",
						item("pane.stack.with", "Stack with neighbor"),
						item("pane.stack.next", "Next in stack"),
						item("pane.stack.previous", "Previous in stack"),
						item("pane.unstack", "Unstack"),
					),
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
					item("layout.next", "Next layout"),
					item("layout.tiling", "Toggle tiling"),
					sep,
					item("layout.rotate", "Rotate"),
					item("layout.equalize", "Equalize"),
					item("layout.float", "Float focused pane"),
					sep,
					item("layout.save", "Save this layout"),
					item("layout.load", "Saved layouts"),
					sep,
					group("Master",
						item("layout.master.position", "Cycle master position"),
						item("layout.master.add", "Add master"),
						item("layout.master.remove", "Remove master"),
						item("layout.master.swap", "Swap with master"),
						item("layout.master.focus", "Focus master"),
					),
					group("Scrolling",
						item("layout.scroll.width", "Next column width"),
						item("layout.scroll.max", "Widest column"),
						item("layout.scroll.consume", "Pull next pane into column"),
						item("layout.scroll.expel", "Move last pane to own column"),
						item("layout.scroll.moveLeft", "Move column left"),
						item("layout.scroll.moveRight", "Move column right"),
					),
					group("Snap",
						item("layout.snap.left", "Snap left"),
						item("layout.snap.right", "Snap right"),
						item("layout.snap.full", "Fill pane area"),
						item("layout.snap.unsnap", "Unsnap"),
					),
				},
			},
			{
				Title: "Workspace",
				Items: []MenuItem{
					item("workspace.next", "Next workspace"),
					item("workspace.previous", "Previous workspace"),
					item("workspace.new", "New workspace"),
					sep,
					group("Switch to workspace", wsSwitch...),
					group("Move pane and follow", wsMove...),
					group("Send pane to workspace", wsSend...),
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
