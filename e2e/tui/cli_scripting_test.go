package tuie2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func splitCLI(t *testing.T, base string, args ...string) (string, string, error) {
	t.Helper()
	pinPreV080Looks(t, base)
	cmd := exec.Command(tuiosBin, args...)
	cmd.Dir = workDirIn(t, base)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
	}
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func TestCLIListsPrintJSON(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)

	dir, _, err := splitCLI(t, base, "layout", "dir")
	if err != nil {
		t.Fatalf("layout dir: %v", err)
	}
	dir = strings.TrimSpace(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tmpl := `{"name":"pair","version":2,"auto_tiling":true,"created_at":"2026-01-02T03:04:05Z","windows":[{},{}]}`
	if err := os.WriteFile(filepath.Join(dir, "pair.json"), []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}

	decode := func(what, out string, v any) {
		t.Helper()
		if err := json.Unmarshal([]byte(out), v); err != nil {
			t.Fatalf("ASSERTION: %s did not print JSON: %v\n%s", what, err, out)
		}
	}

	out, errOut, err := splitCLI(t, base, "layout", "list", "--json")
	if err != nil {
		t.Fatalf("layout list --json: %v\n%s%s", err, out, errOut)
	}
	var layouts []struct {
		Name    string `json:"name"`
		Windows int    `json:"windows"`
		Tiled   bool   `json:"tiled"`
	}
	decode("layout list --json", out, &layouts)
	if len(layouts) != 1 || layouts[0].Name != "pair" || layouts[0].Windows != 2 || !layouts[0].Tiled {
		t.Errorf("ASSERTION: layout list --json = %+v, want one tiled layout pair with 2 windows", layouts)
	}

	out, errOut, err = splitCLI(t, base, "tape", "list", "--json")
	if err != nil {
		t.Fatalf("tape list --json: %v\n%s%s", err, out, errOut)
	}
	var tapes struct {
		Dir   string            `json:"dir"`
		Tapes []json.RawMessage `json:"tapes"`
	}
	decode("tape list --json", out, &tapes)
	if tapes.Dir == "" || tapes.Tapes == nil {
		t.Errorf("ASSERTION: tape list --json = %s, want a dir and a tapes list", out)
	}

	if out, err := tuiosCLI(t, base, "new", "cli", "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}

	out, errOut, err = splitCLI(t, base, "resurrect", "--json")
	if err != nil {
		t.Fatalf("resurrect --json: %v\n%s%s", err, out, errOut)
	}
	var saved []json.RawMessage
	decode("resurrect --json", out, &saved)

	out, errOut, err = splitCLI(t, base, "send-text", "-s", "cli", "--json", "echo SENT")
	if err != nil {
		t.Fatalf("send-text --json: %v\n%s%s", err, out, errOut)
	}
	var sent struct {
		Type string `json:"type"`
	}
	decode("send-text --json", out, &sent)
	if sent.Type != "ok" {
		t.Errorf("ASSERTION: send-text --json = %s, want type ok", out)
	}

	out, errOut, err = splitCLI(t, base, "set-config", "appearance.border_style", "rounded", "-s", "cli", "--json")
	if err != nil {
		t.Fatalf("set-config --json: %v\n%s%s", err, out, errOut)
	}
	var set struct {
		Applied *bool  `json:"applied"`
		Reason  string `json:"reason"`
		Key     string `json:"key"`
	}
	decode("set-config --json", out, &set)
	if set.Applied == nil || *set.Applied || set.Reason == "" || set.Key != "appearance.border_style" {
		t.Errorf("ASSERTION: set-config --json with no client = %s, want applied false with a reason", out)
	}

	out, errOut, err = splitCLI(t, base, "set-config", "appearance.border_style", "rounded", "-s", "cli")
	if err != nil {
		t.Fatalf("set-config: %v\n%s%s", err, out, errOut)
	}
	if strings.TrimSpace(out) != "Set appearance.border_style = rounded" {
		t.Errorf("ASSERTION: set-config stdout = %q, want the line it printed before", out)
	}
	if !strings.HasPrefix(errOut, "Not applied: ") || !strings.Contains(errOut, "client") {
		t.Errorf("ASSERTION: set-config with no client wrote %q on stderr, want a Not applied note that names the client", errOut)
	}
}

func TestCLIRefusesNamesThatDoNotExist(t *testing.T) {
	base := t.TempDir()
	cases := []struct {
		args []string
		next string
	}{
		{[]string{"layout", "delete", "nope"}, "tuios layout list"},
		{[]string{"layout", "export", "nope"}, "tuios layout list"},
		{[]string{"--preview-theme", "nope"}, "tuios list-themes"},
		{[]string{"tape", "show", "nope"}, "tuios tape list"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, "_"), func(t *testing.T) {
			out, err := tuiosCLI(t, base, c.args...)
			if err == nil {
				t.Fatalf("ASSERTION: tuios %s exited 0, want a refusal:\n%s", strings.Join(c.args, " "), out)
			}
			if !strings.Contains(out, `"nope"`) || !strings.Contains(out, c.next) {
				t.Errorf("ASSERTION: tuios %s printed %q, want the name and %q", strings.Join(c.args, " "), out, c.next)
			}
		})
	}
}

// TestSetAgentStateTellsARefusal: the command takes the short name of the
// harness that tuios finds in the pane. A refused report ends with status 1 and
// says why. A report that its own --if-state holds back ends with status 0.
func TestSetAgentStateTellsARefusal(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	gemini := writeAgentScript(t, base, "gemini", "#!/bin/sh\necho gemini ready\nwhile :; do sleep 900; done\n")
	mustCLI(t, base, "new", "refuse", "--detach")
	mustCLI(t, base, "new-window", "g", "-s", "refuse", "--", gemini)
	waitUntil(t, "tuios finds gemini-cli in the pane", uiTimeout, func() (bool, string) {
		st := readAgentState(t, base, "refuse", "g")
		return st.Harness == "gemini-cli" && st.State == "working", fmt.Sprintf("%+v", st)
	})
	report := func(want int, args ...string) string {
		t.Helper()
		_, errOut, err := splitCLI(t, base, append([]string{"set-agent-state", "-s", "refuse", "-w", "g"}, args...)...)
		got := 0
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			got = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("ASSERTION: set-agent-state %v ended with status %d, want %d\n%s", args, got, want, errOut)
		}
		return errOut
	}
	if out := report(1, "idle", "--harness", "codex"); !strings.Contains(out, "Not applied: another agent holds this pane") || !strings.Contains(out, "working") {
		t.Errorf("ASSERTION: the refusal says %q, want the reason and the state", out)
	}
	if out := report(0, "idle", "--if-state", "needs_input"); !strings.Contains(out, "--if-state") {
		t.Errorf("ASSERTION: a report held back by --if-state says %q, want the reason", out)
	}
	if out := report(0, "idle", "--harness", "gemini"); out != "" {
		t.Errorf("ASSERTION: a report with the short name says %q, want nothing", out)
	}
	if st := readAgentState(t, base, "refuse", "g"); st.State != "idle" || st.Harness != "gemini-cli" {
		t.Errorf("ASSERTION: the pane reads %+v, want idle and gemini-cli", st)
	}
}
