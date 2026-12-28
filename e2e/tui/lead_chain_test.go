package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type heldPane struct {
	ID     string   `json:"window_id"`
	Grants []string `json:"grants"`
}

func heldPanes(t *testing.T, base, session string) map[string]heldPane {
	t.Helper()
	list, err := daemonJSON[struct {
		Windows []struct {
			heldPane
			Name string `json:"custom_name"`
		} `json:"windows"`
	}](base, "list-windows", "-s", session)
	if err != nil {
		t.Fatalf("list-windows of %s: %v", session, err)
	}
	out := map[string]heldPane{}
	for _, w := range list.Windows {
		out[w.Name] = w.heldPane
	}
	return out
}

func wantHeld(t *testing.T, when, base, session string, want map[string]string) {
	t.Helper()
	waitUntil(t, when+": the panes hold "+fmt.Sprint(want), 15*time.Second, func() (bool, string) {
		panes := heldPanes(t, base, session)
		for name, grants := range want {
			p, ok := panes[name]
			slices.Sort(p.Grants)
			if !ok || strings.Join(p.Grants, ",") != grants {
				return false, fmt.Sprintf("%+v", panes)
			}
		}
		return true, ""
	})
}

func restartDaemon(t *testing.T, base string, between func()) {
	t.Helper()
	mustCLI(t, base, "kill-server")
	between()
	mustCLI(t, base, "start-server")
}

const (
	workerHolds = "fan,read,task,write"
	onDefault   = ""
)

func writeCrewScript(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\nT='"+tuiosBin+"'\n"+body+"exec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestALeadAndItsAgentsKeepTheirRights runs a lead that starts an agent, as
// agents do. The agent opens a shell and one more agent. It is refused more
// grants, a pane with more grants, and a pane in a folder that is not its own.
// The person takes grants from the lead. All that came from it loses them,
// also after the agent in the middle closed and after a restart. Grants that
// the lead gets back reach nobody.
//
// Negative control: with settleLocked empty, the worker keeps write after the
// lead was cut to read.
func TestALeadAndItsAgentsKeepTheirRights(t *testing.T) {
	base := t.TempDir()
	const sess = "crew"
	startHandoffDaemon(t, base)
	dir := workDirIn(t, base)
	said := filepath.Join(base, "said")
	helper := writeCrewScript(t, filepath.Join(base, "helper.sh"), `"$T" set-agent-state idle`+"\n")
	worker := writeCrewScript(t, filepath.Join(base, "worker.sh"), `"$T" set-agent-state idle`+"\n"+
		`say() { what=$1; shift; "$@" > "$0.out" 2>&1; echo "$what=$? $(tr '\n' ' ' < "$0.out")" >> '`+said+"'; }\n"+
		`say shell "$T" new-window -s crew kid --no-focus -- sleep 600`+"\n"+
		`say agent "$T" start-agent -s crew '`+helper+`' --name helper --no-wait`+"\n"+
		`say own "$T" set-pane-grants -s crew -w worker --grants admin`+"\n"+
		`say more "$T" new-window -s crew more --no-focus --grants admin -- sleep 600`+"\n"+
		`say folder "$T" new-window -s crew folder --no-focus --cwd / -- sleep 600`+"\n"+
		`say lead "$T" send-text -s crew -w lead 'echo typed'`+"\n"+
		"echo done >> '"+said+"'\n")
	lead := writeCrewScript(t, filepath.Join(base, "lead.sh"), `"$T" set-agent-state idle`+"\n"+
		`"$T" start-agent -s crew '`+worker+`' --name worker --no-wait > "$0.out" 2>&1`+"\n")
	mustCall(t, base, "new-session", map[string]any{"name": sess, "command": []string{"sh", lead}, "window_name": "lead", "cwd": dir, "width": 100, "height": 30})
	out := waitFileHas(t, said, "the worker to end its calls", 90*time.Second, func(s string) bool { return strings.HasSuffix(s, "done\n") })
	for what, works := range map[string]bool{"shell": true, "agent": true, "own": false, "more": false, "folder": false, "lead": false} {
		if strings.Contains(out, what+"=0 ") != works {
			t.Errorf("ASSERTION: the call %q must work: %v\n%s", what, works, out)
		}
	}
	evidence := map[string]any{"calls of the worker": out}
	wantHeld(t, "at the start", base, sess, map[string]string{"lead": onDefault, "worker": workerHolds, "kid": workerHolds, "helper": workerHolds})
	if panes := heldPanes(t, base, sess); panes["more"].ID != "" || panes["folder"].ID != "" {
		t.Errorf("ASSERTION: a refused call left a pane: %+v", panes)
	}

	restartDaemon(t, base, func() {})
	wantHeld(t, "after a restart", base, sess, map[string]string{"worker": workerHolds, "kid": workerHolds, "helper": workerHolds})
	mustCLI(t, base, "set-pane-grants", "-s", sess, "-w", "lead", "--grants", "read,write")
	cut := map[string]string{"lead": "read,write", "kid": "read,write", "helper": "read,write"}
	wantHeld(t, "the lead got less", base, sess, cut)
	mustCLI(t, base, "close-window", "-s", sess, "worker")
	restartDaemon(t, base, func() {})
	wantHeld(t, "after the worker closed and a restart", base, sess, cut)
	mustCLI(t, base, "set-pane-grants", "-s", sess, "-w", "lead", "--grants", "read")
	wantHeld(t, "the lead got less again", base, sess, map[string]string{"kid": "read", "helper": "read"})
	mustCLI(t, base, "set-pane-grants", "-s", sess, "-w", "lead", "--grants", "admin")
	wantHeld(t, "the lead got more", base, sess, map[string]string{"lead": "admin", "kid": "read", "helper": "read"})
	evidence["held at the end"] = heldPanes(t, base, sess)
	writeHandoffArtifact(t, evidence)
}

// TestACardStartsWithWhatItsWriterHolds: a pane adds a card for a board that
// starts agents by itself. The person takes grants from that pane and closes
// it, and restarts the daemon. The agent of the card holds what the pane held
// last. The agent of the card that the person added is on the default.
//
// Negative control: with the card left out of settleLocked, the agent of the
// first card holds read, write, fan and task.
func TestACardStartsWithWhatItsWriterHolds(t *testing.T) {
	base, repo := fanFixture(t)
	const sess = "board"
	if out, err := tuiosCLIIn(t, base, repo, "new", sess, "--detach"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	dispatch := func(args ...string) {
		t.Helper()
		waitUntil(t, "tuios saves the change of the dispatch", 60*time.Second, func() (bool, string) {
			out, err := tuiosCLI(t, base, append([]string{"task", "dispatch", "-s", sess}, args...)...)
			return err == nil, out
		})
	}
	dispatch("pause")
	dispatch("mode", "auto", "--agent", "claude")
	said := filepath.Join(base, "said")
	writer := writeCrewScript(t, filepath.Join(base, "writer.sh"), `"$T" task add -s board 'from the writer' > '`+said+"' 2>&1; echo ADD_EXIT=$? >> '"+said+"'\n")
	mustCLI(t, base, "new-window", "-s", sess, "writer", "--no-focus", "--", "sh", writer)
	if out := waitFileHas(t, said, "the writer to add its card", 30*time.Second, func(s string) bool { return strings.Contains(s, "ADD_EXIT=") }); !strings.Contains(out, "ADD_EXIT=0") {
		t.Fatalf("the writer added no card:\n%s", out)
	}
	mustCLI(t, base, "task", "add", "-s", sess, "from the person")
	mustCLI(t, base, "set-pane-grants", "-s", sess, "-w", "writer", "--grants", "read,task")
	mustCLI(t, base, "close-window", "-s", sess, "writer")
	restartDaemon(t, base, func() {})
	dispatch("resume")

	agentOf := func(card string) (held string) {
		t.Helper()
		waitUntil(t, "the agent of the card "+card+" starts", 90*time.Second, func() (bool, string) {
			rows := mustCall(t, base, "list-agents", map[string]any{"all_sessions": true, "all": true})
			for _, row := range rows["agents"].([]any) {
				session, _ := row.(map[string]any)["session"].(string)
				if !strings.Contains(session, card) {
					continue
				}
				for _, p := range heldPanes(t, base, session) {
					if p.ID == row.(map[string]any)["window_id"] {
						slices.Sort(p.Grants)
						held = strings.Join(p.Grants, ",")
						return true, ""
					}
				}
			}
			board, _ := tuiosCLI(t, base, "task", "dispatch", "-s", sess)
			return false, fmt.Sprintf("%v\n%s", rows, board)
		})
		return held
	}
	if held := agentOf("from-the-person"); held != onDefault {
		t.Errorf("ASSERTION: the agent of the person's card holds %q", held)
	}
	if held := agentOf("from-the-writer"); held != "read,task" {
		t.Errorf("ASSERTION: the agent of the writer's card holds %q, and the writer held read and task last", held)
	}
}

// TestANarrowerLinkCutsTheAgentsOverIt: an agent here starts an agent on build,
// and that one opens a shell. The person on build takes rights from this
// machine. Both panes lose them at once, and lose more when the file changes
// while the daemon of build does not run. Typing over the link is refused.
// Rights that this machine gets back reach neither pane.
//
// Negative control: with settleLocked out of storeLinkPolicies, both panes keep
// write after the first change.
func TestANarrowerLinkCutsTheAgentsOverIt(t *testing.T) {
	base, remote := t.TempDir(), remoteMachine(t)
	allow := func(words string) string { return "[hosts.\"*\"]\nallow = [" + words + "]\n" }
	all := allow(`"list", "mail", "open", "write"`)
	writeRemoteConfig(t, remote, all)
	mustCLI(t, remote, "new", "far", "--detach")
	env := hubWithBuild(t, base, remote)
	worker := writeCrewScript(t, filepath.Join(remote, "worker.sh"), `"$T" set-agent-state idle`+"\n"+
		`"$T" new-window -s far kid --no-focus -- sleep 600 > "$0.out" 2>&1`+"\n")
	started := filepath.Join(base, "started")
	lead := writeCrewScript(t, filepath.Join(base, "lead.sh"), `"$T" set-agent-state idle --harness claude-code`+"\n"+
		`"$T" start-agent -s build:far --cwd '`+remote+`' --name worker --no-wait '`+worker+"' > '"+started+"' 2>&1; echo START_EXIT=$? >> '"+started+"'\n")
	mustCLI(t, base, "new-window", "-s", "home", "lead", "--no-focus", "--", "sh", lead)
	if out := waitFileHas(t, started, "the lead to start an agent on build", 60*time.Second, func(s string) bool { return strings.Contains(s, "START_EXIT=") }); !strings.Contains(out, "START_EXIT=0") {
		dumpLinkLogs(t, base, remote)
		t.Fatalf("the lead started no agent on build:\n%s", out)
	}
	wantHeld(t, "at the start", remote, "far", map[string]string{"worker": workerHolds, "kid": workerHolds})

	applyRemoteConfig(t, remote, allow(`"list", "open"`))
	wantHeld(t, "the link got less", remote, "far", map[string]string{"worker": "fan,read", "kid": "fan,read"})
	if out, err := tuiosCLIEnv(t, base, env, "send-text", "-s", "build:far", "-w", "worker", "echo typed"); err == nil {
		t.Errorf("ASSERTION: typing over a link without write went through:\n%s", out)
	}
	restartDaemon(t, remote, func() { writeRemoteConfig(t, remote, allow(`"list"`)) })
	wantHeld(t, "the link got less while the daemon did not run", remote, "far", map[string]string{"worker": "read", "kid": "read"})
	applyRemoteConfig(t, remote, all)
	wantHeld(t, "the link got more", remote, "far", map[string]string{"worker": "read", "kid": "read"})
	mustCLI(t, remote, "set-pane-grants", "-s", "far", "-w", "worker", "--grants", "read,write")
	wantHeld(t, "the person gave more", remote, "far", map[string]string{"worker": "read,write", "kid": "read"})
}
