package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesCopyReportsTheActualResult(t *testing.T) {
	for _, tc := range []struct {
		state        string
		verified     bool
		want, absent string
	}{
		{"cancelled", false, "cancelled", "checked"},
		{"done", false, "done", "checked"},
		{"done", true, "done, checked", "cancelled"},
		{"waiting", false, "waiting", "queued"},
	} {
		m := newNarrowOS(t, 110, 25)
		m.explorer.open = true
		row := session.TransferRow{Name: "brief.txt", ID: "a", State: tc.state, Verified: tc.verified, Files: 1, Dst: session.Endpoint{Host: "build"}}
		m.applyTransferRow(row, false)
		view, _, _, _ := m.renderFilesView()
		text := ansi.Strip(view)
		if !strings.Contains(text, tc.want) || strings.Contains(text, tc.absent) {
			t.Errorf("%s, verified %v: want %q without %q in %s", tc.state, tc.verified, tc.want, tc.absent, text)
		}
	}
}

func TestFilesCopyGroupKeepsAnInterruption(t *testing.T) {
	done := session.TransferRow{State: "done", Verified: true}
	g := filesCopyJob{rows: []session.TransferRow{done, {State: "cancelled"}}}
	if state := g.state(); state != "cancelled" {
		t.Errorf("Partial cancellation says %q", state)
	}
	g = filesCopyJob{job: &filesJob{failed: map[string]string{"b": "offline"}}, rows: []session.TransferRow{done}}
	if state := g.state(); state != "failed" {
		t.Errorf("A failed start says %q", state)
	}
}
