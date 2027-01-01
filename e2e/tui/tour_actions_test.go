package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestTourMouseActions(t *testing.T) {
	type step struct{ title, button string }
	for _, tc := range []struct {
		id    string
		steps []step
		end   string
	}{
		{"start", []step{{"Open a pane", "Open"}, {"Open one more", "Open"}, {"Move between panes", "Focus"}, {"The dock", "Next"}, {"The menu", "Open"}}, "Find the rest"},
		{"workspaces", []step{{"Your workspaces", "Next"}, {"Go and come back", "Switch"}, {"Take a pane with you", "Next"}, {"Change the layout", "Open"}, {"The scrolling layout", "Next"}, {"The scratch pane", "Toggle"}}, ""},
		{"copy", []step{{"Copy mode", "Open"}, {"Move around", "Next"}, {"Find a word", "Search"}, {"Copy text", "Select"}}, "Or use the mouse"},
		{"sessions", []step{{"Your session", "Next"}, {"See your sessions", "Open"}, {"Go to a session", "row"}}, "Leave and come back"},
		{"tiling", []step{{"Split right", "Split"}, {"Change the width", "Resize"}, {"Swap places", "Swap"}, {"Split down", "Split"}, {"Zoom a pane", "Toggle"}, {"See all panes", "Toggle"}}, ""},
		{"floating", []step{{"Float this pane", "Float"}, {"Make room to move", "Resize"}, {"Move the pane", "Move"}, {"Pin a view", "Pin"}, {"Tile this pane", "Tile"}, {"Open the scratch pane", "Toggle"}}, ""},
		{"layouts", []step{{"Master and stack", "Apply"}, {"Change the master", "Next"}, {"Scroll across panes", "Apply"}, {"Size a column", "Resize"}, {"Return to splits", "Apply"}}, "Balance the splits"},
		{"selection", []step{{"Read the output", "Open"}, {"Select a line", "Select"}, {"Extend the selection", "Next"}, {"Clear the selection", "Clear"}, {"Select a block", "Select"}}, "Choose the columns"},
		{"commands", []step{{"Open the palette", "Open"}, {"Find the help", "Open"}, {"Open the pane menu", "context"}, {"See the next key", "Open"}}, ""},
		{"appearance", []step{{"Browse settings", "Open"}, {"Find a setting", "Open"}, {"Inspect the keys", "Open"}, {"Preview a theme", "Open"}}, "Choose a look"},
		{"navigate", []step{{"Search everywhere", "Open"}, {"Limit the list", "Open"}, {"Visit another workspace", "Switch"}}, "Return to a pane"},
		{"tasks", []step{{"Open the agents page", "Open"}, {"See the tasks", "Open"}}, "Change the layout"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			base := t.TempDir()
			tiled := "true"
			if tc.id == "start" {
				tiled = "false"
			}
			writeConfig(t, base, "[startup]\ndaemon = true\ntiled = "+tiled+"\nlayout = \"bsp\"\n[appearance]\nmotion = \"none\"\n[appearance.selection]\ncopy_command = \"cat >/dev/null\"\n")
			term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true, dir: t.TempDir()})
			waitBoot(t, term)
			if tc.id != "start" {
				newWindow(t, term)
			}
			if tc.id == "tasks" {
				mustCLI(t, base, "set-agent-state", "working", "-w", "0", "--harness", "claude-code")
				waitUntil(t, "board available", uiTimeout, func() (bool, string) {
					list, _ := tuiosCLI(t, base, "tour")
					return strings.Contains(list, "tasks "), list
				})
			}
			if tc.id == "copy" {
				sendKeys(t, term, "i", "echo needle", tuitest.Enter)
				waitText(t, term, "output", "needle")
			}
			mustCLI(t, base, "tour", tc.id)
			for _, st := range tc.steps {
				waitText(t, term, st.title, st.title)
				switch st.button {
				case "context":
					mouseClick(t, term, 12, 0, tuitest.MouseRight, 0)
				case "row":
					clickOnText(t, term, "current")
				default:
					clickTourButton(t, term, st.button)
					switch st.button {
					case "Switch", "Toggle":
						if st.button == "Switch" || strings.Contains(st.title, "scratch") {
							if strings.Contains(st.title, "scratch") {
								waitText(t, term, "scratch", "─ scratch ─")
							} else {
								waitText(t, term, "other workspace", "2 ")
							}
							clickTourButton(t, term, st.button)
						}
					case "Search":
						waitText(t, term, "search input", "Find")
						sendKeys(t, term, "needle")
						if err := term.WaitStable(uiTimeout); err != nil {
							t.Fatal(err)
						}
						clickTourButton(t, term, "Find")
					case "Select":
						if tc.id == "copy" {
							if err := term.WaitStable(uiTimeout); err != nil {
								t.Fatal(err)
							}
							clickTourButton(t, term, "Copy")
						}
					}
				}
			}
			if tc.end != "" {
				waitText(t, term, "next card", tc.end)
			} else {
				waitGone(t, term, "last card", tc.steps[len(tc.steps)-1].title)
			}
		})
	}
}
