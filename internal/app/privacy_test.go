package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/charmbracelet/x/ansi"
)

func TestPrivacyClient(t *testing.T) {
	withSidebar(t, false, "left", 0)
	m := newNarrowOS(t, 68, 10)
	m.Settings.SidebarEnabled = false
	m.SessionName = "demo"
	a := newTestWindow(t, "private", 34, 9)
	b := newTestWindow(t, "shared", 34, 9)
	b.X = 34
	a.Workspace, b.Workspace = m.CurrentWorkspace, m.CurrentWorkspace
	m.Windows = []*terminal.Window{a, b}
	m.FocusedWindow = 0
	write := func(w *terminal.Window, s string) {
		w.LockIO()
		_, _ = w.Terminal.Write([]byte(s))
		w.UnlockIO()
		w.MarkContentDirty()
	}
	write(a, "Internal notes\r\nProject Heron")
	write(b, "Release checklist\r\ntoken=abc123\r\nBuild 界42 ready")
	frame := func() string { return ansi.Strip(m.composedFrame().Text()) }
	before := frame()
	t.Logf("Before\n%s", before)
	if !strings.Contains(before, "Project Heron") || !strings.Contains(before, "token=abc123") {
		t.Fatal("incomplete fixture")
	}
	m.RunTuiosCommand("privacy mark")
	m.FocusedWindow = 1
	m.RunTuiosCommand("privacy match '界[0-9]+'")
	m.RunTuiosCommand("privacy match '['")
	m.FocusedWindow = 0
	m.RunTuiosCommand("privacy on")
	m.DismissNotifications()
	after := frame()
	t.Logf("After\n%s", after)
	for _, s := range []string{"Project Heron", "token", "abc123", "界42"} {
		if strings.Contains(after, s) {
			t.Errorf("visible %q", s)
		}
	}
	for _, s := range []string{"PRIVACY", privateLabel, "Build ████ ready"} {
		if !strings.Contains(after, s) {
			t.Errorf("missing %q", s)
		}
	}
	if len(m.commandLineHistory) > 0 {
		t.Error("command persisted")
	}
	if !strings.Contains(strings.Join(navScreenText(a, 20), ""), "Project Heron") || !strings.Contains(strings.Join(navScreenText(b, 20), ""), "abc123") {
		t.Fatal("source changed")
	}
	peer := newNarrowOS(t, 68, 10)
	if peer.privacy.on || peer.panePrivate(a.ID) {
		t.Fatal("another client changed")
	}
	peer.PrivacyCommand("on")
	if !peer.panePrivate(a.ID) || peer.privacy.panes[peer.privacyKey(b.ID)].Pattern != "界[0-9]+" {
		t.Fatal("rules lost")
	}
	peer.AttachedHost = "lab"
	if peer.panePrivate(a.ID) {
		t.Error("different machine")
	}
	m.PrivacyCommand()
	if s := frame(); !strings.Contains(s, "Project Heron") || !strings.Contains(s, "token=abc123") || strings.Contains(s, "PRIVACY") {
		t.Fatal(s)
	}
}
func TestPrivacyWrap(t *testing.T) {
	withSidebar(t, false, "left", 0)
	w := newTestWindow(t, "wrap", 14, 6)
	m := newTestOS(w)
	w.LockIO()
	_, _ = w.Terminal.Write([]byte("1234567890heron"))
	w.UnlockIO()
	w.MarkContentDirty()
	m.PrivacyCommand("match", "heron")
	m.PrivacyCommand("on")
	body := ansi.Strip(m.maskedBody(w, m.renderTerminal(w, true, false)))
	if strings.Count(body, "█") != 5 || strings.Contains(body, "he") {
		t.Fatal(body)
	}
}

func TestPrivacyScrollbackCopy(t *testing.T) {
	withSidebar(t, false, "left", 0)
	w := newTestWindow(t, "history", 32, 6)
	m := newTestOS(w)
	w.LockIO()
	_, _ = w.Terminal.Write([]byte("secret=apple\r\nline2\r\nline3\r\nline4\r\nline5\r\nline6\r\n"))
	w.UnlockIO()
	w.ScrollbackOffset = w.ScrollbackLen()
	if w.ScrollbackOffset == 0 {
		t.Fatal("empty history")
	}
	m.PrivacyCommand("on")
	body := ansi.Strip(m.maskedBody(w, m.renderTerminal(w, true, false)))
	if strings.Contains(body, "apple") || !strings.Contains(body, "█████") {
		t.Fatal(body)
	}
	var raw strings.Builder
	w.RLockIO()
	w.AppendScrollbackSelection(&raw, 0, 0, 0, 11)
	w.RUnlockIO()
	if !strings.Contains(raw.String(), "secret=apple") {
		t.Fatal(raw.String())
	}
}

func TestPrivacyNavigatorOtherSession(t *testing.T) {
	m := navTestOS(t)
	m.privacy = privacyState{on: true, panes: map[string]privacyRule{"lab\x00x": {Marked: true}}}
	s := &m.navigator.sessions[1]
	s.Host = "lab"
	p := navPane{ID: "x", Name: "Heron", Workspace: 1}
	p.setText([]string{"token=apricot"})
	m.ApplyNavigatorLoaded(NavigatorLoadedMsg{Gen: m.navigator.gen, Sessions: []navSession{{Host: s.Host, Name: s.Name, Panes: []navPane{p}}}})
	m.navigator.layout = navLayoutGrid
	m.renderNavigator()
	c := frameCanvas{Buffer: *m.kit.byID["navigator"].frame.Buf}
	if grid := ansi.Strip(c.Render()); strings.Contains(grid, "Heron") || !strings.Contains(grid, privateLabel) {
		t.Errorf("private title in grid: %s", grid)
	}
	for _, q := range []string{"apricot", "orchard"} {
		m.NavigatorSetQuery(q)
		m.ApplyNavigatorDeep(NavigatorDeepMsg{Gen: m.navigator.deepGen, Query: q, Hits: map[string]string{navDeepKey("lab", "two", "x"): "orchard"}})
		if rows := m.navigatorRows(); len(rows) != 0 {
			t.Errorf("private search hit for %q: %+v", q, rows)
		}
	}
}
