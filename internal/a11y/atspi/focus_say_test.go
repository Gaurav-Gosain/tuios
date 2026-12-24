//go:build linux

package atspi

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

func paneTree(focus string, panel *a11y.Node) a11y.Tree {
	frame := a11y.Node{ID: "frame", Role: a11y.RoleFrame, Kids: []a11y.Node{
		{ID: "pane:a", Role: a11y.RoleTerminal, Name: "shell", Desc: "/home/me/src/tuios", Pos: "Pane 1 of 2"},
		{ID: "pane:b", Role: a11y.RoleTerminal, Name: "shell", Desc: "/home/me/src/tuios", Pos: "Pane 2 of 2"},
	}}
	if panel != nil {
		frame.Kids = append(frame.Kids, *panel)
	}
	return a11y.Tree{Root: a11y.Node{ID: "app", Role: a11y.RoleApplication, Kids: []a11y.Node{frame}}, Focus: focus}
}

func untitled(focus string) a11y.Tree {
	t := paneTree(focus, nil)
	t.Root.Kids[0].Kids[0].Name = "Pane 1"
	t.Root.Kids[0].Kids[1].Name = "Pane 2"
	return t
}

// TestFocusSayFollowsTheKeyboard: each move of the focus gives one
// announcement that names the new place, with the pane position when pane
// names are the same and the dialog name when a dialog opens. A pane's
// path is its description and is not spoken. Negative control: return
// n.Name alone from focusSay.
func TestFocusSayFollowsTheKeyboard(t *testing.T) {
	palette := &a11y.Node{ID: "panel:palette", Role: a11y.RoleDialog, Name: "Commands", Kids: []a11y.Node{
		{ID: "panel:palette:0", Role: a11y.RoleListItem, Name: "Run a program"},
		{ID: "panel:palette:1", Role: a11y.RoleListItem, Name: "Start the screen saver"},
	}}
	empty := &a11y.Node{ID: "panel:quit", Role: a11y.RoleDialog, Name: "Quit"}
	cases := []struct {
		name     string
		old, cur a11y.Tree
		want     string
	}{
		{"next pane", paneTree("pane:a", nil), paneTree("pane:b", nil), "shell, Pane 2 of 2"},
		{"palette opens", paneTree("pane:a", nil), paneTree("panel:palette:0", palette), "Commands dialog, Run a program"},
		{"row moves", paneTree("panel:palette:0", palette), paneTree("panel:palette:1", palette), "Start the screen saver"},
		{"dialog with no rows", paneTree("pane:a", nil), paneTree("panel:quit", empty), "Quit dialog"},
		{"palette closes", paneTree("panel:palette:1", palette), paneTree("pane:a", nil), "shell, Pane 1 of 2"},
		{"no move", paneTree("pane:a", nil), paneTree("pane:a", nil), ""},
		{"untitled pane", paneTree("pane:a", nil), untitled("pane:b"), "Pane 2 of 2"},
	}
	for _, c := range cases {
		if got := focusSay(&c.old, &c.cur); got != c.want {
			t.Errorf("%s: focusSay = %q, want %q", c.name, got, c.want)
		}
	}
}
