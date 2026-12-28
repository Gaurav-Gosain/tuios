//go:build mygo0

package phone

import "github.com/Gaurav-Gosain/mygo/v2/ui"

type backStep struct {
	name  string
	leave func()
}

func (a *App) onBack(name string, leave func()) {
	a.inPage = append(a.inPage, backStep{name, leave})
}

func (a *App) overBack(name string, leave func()) {
	a.over = append(a.over, backStep{name, leave})
}

func (a *App) takeBack(c *ui.Context) {
	a.steps = append(append(a.steps[:0], a.inPage...), a.over...)
	if len(a.steps) > 0 || a.page() != nil {
		c.OnWindowShortcut(0, ui.KeyBack, func() { a.Back() })
	}
}

// Back closes the topmost thing that is open, and then leaves the page, the
// tab and, when it returns false, the app. What is open is what the last frame
// drew with onBack, and over that with overBack.
func (a *App) Back() bool {
	if n := len(a.steps); n > 0 {
		step := a.steps[n-1]
		a.steps = a.steps[:n-1]
		step.leave()
		a.redraw()
		return true
	}
	leave := a.page()
	if leave == nil {
		return false
	}
	leave()
	return true
}

func (a *App) leavePage() {
	if leave := a.page(); leave != nil {
		leave()
	}
}

func (a *App) page() func() {
	top := a.top()
	switch {
	case a.sidebarHidden:
		return func() { a.sidebarHidden = false }
	case top != nil && top.Kind == routePreviewPage && a.preview != nil && a.preview.page != nil && a.preview.page.State().CanBack:
		return a.preview.page.Back
	case top != nil:
		if _, ok := a.focusedPane(*top); ok {
			return func() { a.top().Window = "" }
		}
		return func() { a.stack = a.stack[:len(a.stack)-1] }
	case a.searching && (a.tab == TabInbox || a.tab == TabAgents):
		return a.endSearch
	case a.tab != TabInbox:
		return func() { a.tab = TabInbox }
	}
	return nil
}
