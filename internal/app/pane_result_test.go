package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestPaneResultTitle(t *testing.T) {
	w := newTestWindow(t, "window-1", 64, 10)
	m := newTestOS(w)
	w.ResultSummary = "Exit 7 · 85 ms · 6 B"
	w.CustomName = "資料"
	w.Logging = true
	for _, width := range []int{4, 12, 60} {
		title := windowTitleText(w, "", 1, width, &m.Settings)
		t.Logf("%d cells: %s", width, title)
		if !strings.Contains(title, "7") || lipgloss.Width(title) > width || width == 60 && (!strings.Contains(title, w.ResultSummary) || !strings.Contains(title, paneLogBadge) || !strings.Contains(title, w.CustomName)) {
			t.Fatal(title)
		}
	}
}

func TestPaneResultOpen(t *testing.T) {
	w := newTestWindow(t, "window-1", 64, 10)
	m := newTestOS(w)
	m.IsDaemonSession, m.SessionName = true, "work"
	w.ResultID, w.ResultSummary = "p:1", "Exit 7 · 85 ms · 6 B"
	calls := 0
	nonce := "attached"
	m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		calls++
		if verb != "preview-result" || p["window"] != w.ID || p["session"] != "work" || p["result_id"] != "p:1" || p["human_nonce"] != "attached" || p["path"] != nil {
			t.Fatalf("%s %v", verb, p)
		}
		return []byte(`{"text":"first\n","truncated":true}`), nil
	}, func() string { return nonce })
	var open CommandPaletteItem
	for _, it := range GetCommandPaletteItems() {
		if it.Name == "Open result log" {
			open = it
		}
	}
	if open.Action == nil || calls != 0 {
		t.Fatal("missing action or automatic read")
	}
	_, cmd := open.Action(m)
	if cmd == nil {
		t.Fatal("no preview")
	}
	msg := cmd().(quickLookMsg)
	m.CloseQuickLook()
	next := m.openResultLog()
	m.applyQuickLook(msg)
	if m.quickLook.res != nil {
		t.Fatal("old preview returned after reopen")
	}
	m.applyQuickLook(next().(quickLookMsg))
	r := m.quickLook.res
	if !m.QuickLookFree() || !m.QuickLookInside() || !quickLookText(r) || strings.Join(r.lines, "") != "first" || !strings.Contains(r.target.name, "256 KiB") {
		t.Fatalf("preview = %+v", r)
	}
	if m.QuickLookNextView() != nil || m.QuickLookOpenEditor() != nil || m.QuickLookParent() != nil || m.quickLookWindow() != nil || calls != 2 {
		t.Fatal("preview reopened a path")
	}
	for _, change := range []func(){func() { w.ResultID = "p:2" }, func() { w.PTYID = "replacement" }, func() { nonce = "new" }, func() { m.AttachedHost = "remote" }} {
		w.ResultID, w.PTYID, nonce, m.AttachedHost = "p:1", "local", "attached", ""
		cmd = m.openResultLog()
		msg = cmd().(quickLookMsg)
		change()
		m.applyQuickLook(msg)
		if m.QuickLookOpen() {
			t.Fatal("delivered a stale preview")
		}
	}
	if m.openResultLog() != nil {
		t.Fatal("opened a local file for a remote session")
	}
}

func TestPaneResultMissingLog(t *testing.T) {
	w := newTestWindow(t, "window-1", 64, 10)
	m := newTestOS(w)
	m.IsDaemonSession, m.SessionName = true, "work"
	w.ResultID, w.ResultSummary = "p:1", "Exit 0 · 85 ms · 6 B"
	m.SetInboxVerbCaller(func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return nil, &session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: "The log is missing. Check the tool report."}
	}, func() string { return "attached" })
	m.applyQuickLook(m.openResultLog()().(quickLookMsg))
	if r := m.quickLook.res; r == nil || r.kind != "error" || !strings.Contains(r.note, "missing") || !strings.Contains(r.note, "Exit 0") {
		t.Fatalf("missing log: %+v", r)
	}
}
