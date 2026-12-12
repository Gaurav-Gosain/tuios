// Package menus builds the right-click menus of guios2 on the shared
// menu look: the session menu here, used by the sidebar and the pane.
package menus

import (
	"runtime"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/accent"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
)

// Session is what the session menu needs. A nil func turns its row off.
type Session struct {
	// Accent is the session's colour, "" for none. Theme is the tuios
	// theme the swatches take their colours from.
	Accent, Theme string

	Rename    func()
	SetAccent func(name string)
	Move      func()
	CopyID    func()
	CopyDir   func()
	Reveal    func()
	Close     func()
}

// FileManager names the system's file manager.
func FileManager() string {
	switch runtime.GOOS {
	case "darwin":
		return locales.FileManagerFinder()
	case "windows":
		return locales.FileManagerExplorer()
	}
	return locales.FileManagerFiles()
}

// SessionMenu returns the build function of the session menu.
func SessionMenu(sess func() Session) func(*ui.Menu) {
	return menu.Of(func(m *ui.Menu) {
		c := sess()
		item(m, locales.SessionRename(), c.Rename)
		if c.SetAccent != nil {
			accent.Submenu(m, c.Theme, c.Accent, c.SetAccent)
		} else {
			m.Item(locales.AccentMenu()).Disabled(true)
		}
		item(m, locales.SessionMoveToProject(), c.Move)
		m.Separator()
		item(m, locales.SessionCopyId(), c.CopyID)
		item(m, locales.SessionCopyDirectory(), c.CopyDir)
		item(m, locales.SessionRevealIn(FileManager()), c.Reveal)
		m.Separator()
		if it := item(m, locales.ActionCloseSession(), c.Close); c.Close != nil {
			it.Danger()
		}
	})
}

func item(m *ui.Menu, label string, run func()) *ui.MenuItem {
	it := m.Item(label).Disabled(run == nil)
	if run != nil {
		it.OnClick(run)
	}
	return it
}
