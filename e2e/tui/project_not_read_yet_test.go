package tuie2e

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestNewTaskWaitsForTheProject presses enter in the New task sheet before
// tuios read which project the pane's folder has. The card waits, and it then
// carries the project.
//
// How this could pass wrongly, written down first:
//   - The project could be read before the press. The knob
//     project_read_hold_ms holds the read for four seconds, and the test waits
//     for the words that say tuios still looks.
//   - The toast could name the project and the card not carry it. The card is
//     read back from the daemon.
//
// Negative control, recorded in NEGATIVE_CONTROLS.md: before the change the
// card goes to the session with no project.
func TestNewTaskWaitsForTheProject(t *testing.T) {
	base, work, term := startWithKnob(t, "project_read_hold_ms=4000")
	dir := artifactDir(t)
	for _, args := range [][]string{{"init", "-q", work}, {"-C", work, "remote", "add", "origin", "git@example.com:acme/api.git"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	sendKeys(t, term, tuitest.Ctrl('b'), "+")
	waitText(t, term, "the New task sheet", "the first line is its title", "Project")
	sendKeys(t, term, "Fix the retry test")
	waitText(t, term, "the title", "Fix the retry test")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "the sheet waits for the project", "tuios looks for the project")
	saveArtifact(t, term, dir, "project-waits")
	savePNG(t, term.Screen(), hostPalette(t, ""), dir, "project-waits")
	waitText(t, term, "the card of the project", "Added t1 to acme/api.")
	out, err := tuiosCLI(t, base, "call", "list-tasks", `{"session":"home"}`)
	if err != nil {
		t.Fatalf("list-tasks: %v\n%s", err, out)
	}
	var res struct {
		Tasks []struct{ Title, Project string }
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &res); err != nil {
		t.Fatalf("list-tasks answer: %v\n%s", err, out)
	}
	if len(res.Tasks) != 1 || res.Tasks[0].Project != "example.com/acme/api" {
		t.Fatalf("ASSERTION: the tasks are %+v, want one card of project example.com/acme/api", res.Tasks)
	}
	alive(t, term, "after the card")
}
