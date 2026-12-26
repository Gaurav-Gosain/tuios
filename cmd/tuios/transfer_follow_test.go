package main

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestCopyHeadingUsesTerminalForeground(t *testing.T) {
	f := follower{pal: theme.UIPtr(), width: 80}
	r := &copyRow{State: "running", Name: "notes.tar", Dst: session.Endpoint{Host: "build", Path: "/notes.tar"}}
	want := lipgloss.NewStyle().Bold(true).Render("notes.tar") + "  to build:/notes.tar"
	if got := f.block(r)[0]; got != want {
		t.Fatalf("heading = %q, want %q", got, want)
	}
}
