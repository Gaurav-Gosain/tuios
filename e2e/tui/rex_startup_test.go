package tuie2e

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// TestRexStartupCommand: in backend mode, tuios_check gives the Startup
// command that makes each new Rex block a tuios pane, and fix=true sets it
// only when a Rex app asked. rex do from a shell is no app, so the check
// must say what to set and set nothing.
//
// How it could pass wrongly, written down first:
//   - The command could name a tuios that the Rex shell does not find: it
//     must start with the full path tuios.lua runs.
//   - A run with no app could claim the setting: startup_set must be false,
//     and the note must hold the command.
//
// NEGATIVE CONTROL: with backend mode off, tuios_check gives no command and
// fix=true says that backend mode is off.
func TestRexStartupCommand(t *testing.T) {
	requireReal(t, "it runs tuios_check in a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	type check struct {
		Command string `json:"startup_command"`
		Set     *bool  `json:"startup_set"`
		Note    string `json:"startup_note"`
	}
	run := func(r *rexBackend) check {
		t.Helper()
		r.run("new", "plain")
		out, _ := r.try("do", "-s", "plain", "tuios_check", "fix=true")
		saveText(t, "check", out)
		var c check
		if i := strings.Index(out, "{"); i < 0 || json.NewDecoder(strings.NewReader(out[i:])).Decode(&c) != nil {
			t.Fatalf("tuios_check gave no JSON: %s", out)
		}
		return c
	}

	t.Run("backend off", func(t *testing.T) {
		c := run(newRexBackend(t, base, ""))
		if c.Command != "" || c.Set != nil || !strings.Contains(c.Note, "Backend mode is off") {
			t.Errorf("ASSERTION: with backend mode off, the check gave %+v", c)
		}
	})

	c := run(newRexBackend(t, base, ", backend = true"))
	want := tuiosBin + " pane-view --new"
	if c.Command != want {
		t.Errorf("ASSERTION: the Startup command is %q, want %q", c.Command, want)
	}
	if c.Set == nil || *c.Set || !strings.Contains(c.Note, want) {
		t.Errorf("ASSERTION: with no Rex app, startup_set must be false and the note must name the command: %s", jsonString(c.Note))
	}
}
