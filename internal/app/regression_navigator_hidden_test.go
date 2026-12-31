package app

import "testing"

func TestNavigatorSkipsHiddenQuickRow(t *testing.T) {
	m := openNavOS(t)
	m.Height = 14
	m.navigator.list.Reset()
	m.navigator.searching = false
	m.navigator.sessions = make([]navSession, 10)
	for i := range m.navigator.sessions {
		m.navigator.sessions[i] = navSession{Name: string(rune('a' + i)), Current: true}
	}
	if m.navigatorVisibleRows() >= 9 || m.NavigatorRowCount() < 9 {
		t.Fatal("The ninth row must be off the screen.")
	}
	if !m.NavigatorQuickKey("9") || !m.NavigatorOpen() {
		t.Fatal("A hidden row took the key.")
	}
	if !m.NavigatorQuickKey("1") || m.NavigatorOpen() {
		t.Fatal("The first visible row did not take the key.")
	}
}
