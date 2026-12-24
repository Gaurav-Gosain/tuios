package app

import (
	"errors"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func openNavOS(t *testing.T) *OS {
	t.Helper()
	m, _ := sectionsTestOS(t, 120, 30)
	m.DaemonClient, m.IsDaemonSession = nil, false
	m.OpenNavigator()
	return m
}

func navCursorOnPane(t *testing.T, m *OS, id string) {
	t.Helper()
	for i, r := range m.navigatorRows() {
		if r.Kind == navRowPane && m.navigator.sessions[r.Session].Panes[r.Pane].ID == id {
			m.navigator.list.Cursor = i
			return
		}
	}
	t.Fatalf("no row for pane %s", id)
}

// TestNavigatorCursorStaysOnARow: when the last row goes away, the cursor goes
// to the row that is last now, so the next key still has a row to act on.
func TestNavigatorCursorStaysOnARow(t *testing.T) {
	for name, remove := range map[string]func(m *OS){
		"refresh": func(m *OS) { m.navigatorRefreshCurrent() },
		"reload":  func(m *OS) { m.navigatorReload() },
		"loaded": func(m *OS) {
			m.ApplyNavigatorLoaded(NavigatorLoadedMsg{Gen: m.navigator.gen, Sessions: []navSession{m.navigatorCurrentSession()}})
		},
	} {
		m := openNavOS(t)
		navCursorOnPane(t, m, "cccccccc3333")
		if last := len(m.navigatorRows()) - 1; m.navigator.list.Cursor != last {
			t.Fatalf("%s: the pane is on row %d, want the last row %d", name, m.navigator.list.Cursor, last)
		}
		m.Windows = m.Windows[:2]
		remove(m)
		if _, _, ok := m.navigatorTarget(); !ok {
			t.Errorf("%s: cursor %d is on none of the %d rows", name, m.navigator.list.Cursor, len(m.navigatorRows()))
		}
	}
}

// TestNavigatorMenuActsOnItsOwnRow: the row of an open menu goes away, because
// another client closed the pane. The menu must close, and no action of it may
// reach the row that took the place.
func TestNavigatorMenuActsOnItsOwnRow(t *testing.T) {
	m := openNavOS(t)
	navCursorOnPane(t, m, "aaaaaaaa1111")
	m.navigatorMenuAt(10, 10)
	cm := m.ContextMenu
	if cm == nil {
		t.Fatal("the menu did not open")
	}
	m.Windows = m.Windows[1:]
	m.navigatorRefreshCurrent()
	if m.ContextMenuActive() {
		t.Errorf("the menu %q is still open after its pane went away", cm.Title)
	}
	m.carryMenuTarget(cm)
	m.NavigatorRunMenu(navActionClose)
	if m.ShowSessionClose {
		t.Errorf("Close on the menu of a pane that is gone asks about pane %q", m.SessionCloseWindow)
	}

	m = openNavOS(t)
	navCursorOnPane(t, m, "bbbbbbbb2222")
	m.navigatorMenuAt(10, 10)
	m.Windows = m.Windows[1:]
	m.navigatorRefreshCurrent()
	if !m.ContextMenuActive() {
		t.Fatal("the menu closed when another pane went away")
	}
	m.carryMenuTarget(m.ContextMenu)
	m.NavigatorRunMenu(navActionClose)
	if m.SessionCloseWindow != "bbbbbbbb2222" {
		t.Errorf("Close asks about pane %q, want the pane of the menu", m.SessionCloseWindow)
	}
}

// TestNavigatorShowsAChangeWithoutADaemon: with no daemon, no state push comes
// after a change, so the change itself must bring the list up to date.
func TestNavigatorShowsAChangeWithoutADaemon(t *testing.T) {
	names := func(m *OS) string {
		out := ""
		for _, p := range m.navigator.sessions[0].Panes {
			out += p.Name + " "
		}
		return out
	}
	m := openNavOS(t)
	m.BeginRenameWindow(m.Windows[0])
	m.SetRenameText("editor")
	m.CommitRename()
	if got := names(m); got != "editor refactor build " {
		t.Errorf("after a rename the navigator lists %q", got)
	}
	m.Windows = append(m.Windows, &terminal.Window{ID: "ffffffff6666", CustomName: "extra", Workspace: 1})
	m.navigatorRefreshCurrent()
	m.DeleteWindow(3)
	if got := names(m); got != "editor refactor build " {
		t.Errorf("after a close the navigator lists %q", got)
	}
}

// TestNavigatorMenuOpensBeforeTheRowIsDrawn: the menu opens for a row that no
// frame has shown yet, such as right after the navigator opens or after G. The
// next frame puts it below that row.
func TestNavigatorMenuOpensBeforeTheRowIsDrawn(t *testing.T) {
	m := openNavOS(t)
	m.NavigatorOpenMenu()
	if !m.ContextMenuActive() {
		t.Fatal("the menu key did nothing before the first frame")
	}
	m.renderOverlays()
	h, ok := m.overlayHitByKind("navigator")
	if !ok {
		t.Fatal("the navigator was not drawn")
	}
	want := overlay.Rect{}
	for _, r := range h.Rows {
		if r.Idx == m.navigator.list.Cursor {
			want = r.Rect
		}
	}
	if m.ContextMenu.AnchorY != h.OriginY+want.Y1 {
		t.Errorf("the menu is anchored at line %d, want %d, below its row", m.ContextMenu.AnchorY, h.OriginY+want.Y1)
	}
}

// TestNavigatorReadsAgainAfterAFailure: a close or a rename that fails, because
// another client was first, must read the sessions again.
func TestNavigatorReadsAgainAfterAFailure(t *testing.T) {
	m := navTestOS(t)
	if m.applyNavigatorClosed(navigatorClosedMsg{Err: errors.New("gone")}) == nil {
		t.Error("a failed close does not read the sessions again")
	}
	m = navTestOS(t)
	gen := m.navigator.gen
	m.Update(RenameAppliedMsg{Err: errors.New("gone")})
	if m.navigator.gen == gen {
		t.Error("a failed rename does not read the sessions again")
	}
}
