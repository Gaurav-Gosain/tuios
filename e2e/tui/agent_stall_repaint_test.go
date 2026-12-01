package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const blinkAgent = `#!/bin/bash
printf 'blinkagent ready> '
while :; do
  printf '\033[7m \033[27m\b'
  read -r -t 1 _
  printf ' \b'
  read -r -t 1 _
done
`

const countAgent = `#!/bin/bash
printf 'countagent ready\n'
n=0
while :; do
  n=$((n+1))
  printf '\rworking %d' "$n"
  read -r -t 1 _
done
`

const stallRepaintStall = 2

func stallRepaintFixture(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	bin := filepath.Join(base, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"tuiosblinkagent": blinkAgent, "tuioscountagent": countAgent} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeConfig(t, base, "[daemon]\n"+
		"agent_binaries = [\"tuiosblinkagent\", \"tuioscountagent\"]\n"+
		"agent_detect_seconds = 1\n"+
		"agent_stall_seconds = 2\n")
	if out, err := tuiosCLI(t, base, "new", "stall", "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "set-window", "-s", "stall", "--name", "AGENTPANE"); err != nil {
		t.Fatalf("name the pane: %v\n%s", err, out)
	}
	return base
}

// TestStallTimerIgnoresARepaintThatChangesNoText runs an agent that only
// blinks its cursor and one whose text keeps changing. The blinking one goes
// from working to a quiet state within a few stall windows and stays there;
// the counting one stays working. The log of every read is the artifact.
func TestStallTimerIgnoresARepaintThatChangesNoText(t *testing.T) {
	stall := stallRepaintStall * time.Second
	for _, tc := range []struct {
		name, program string
		wantWorking   bool
	}{
		{"blink", "tuiosblinkagent", false},
		{"count", "tuioscountagent", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := stallRepaintFixture(t)
			log := &stateLog{name: "stall-repaint-" + tc.name}
			defer log.save(t)
			if out, err := tuiosCLI(t, base, "send-text", "-s", "stall", "-w", "AGENTPANE", tc.program+"\n"); err != nil {
				t.Fatalf("start %s: %v\n%s", tc.program, err, out)
			}
			st := waitAgentState(t, base, "stall", "AGENTPANE", "working", "", log, "detected as working")
			if st.Source != "detect" {
				t.Fatalf("the pane is working from %q, want the detector", st.Source)
			}

			if tc.wantWorking {
				stayTrue(t, "an agent whose text changes every second stays working", 3*stall, func() (bool, string) {
					st := readAgentState(t, base, "stall", "AGENTPANE")
					if st.State != "working" {
						log.add("%-44s state=%s source=%s", "counter demoted", st.State, st.Source)
					}
					return st.State == "working", fmt.Sprintf("state=%s source=%s", st.State, st.Source)
				})
				log.add("%-44s state=working for %s", "counter kept working", 3*stall)
				return
			}

			waitUntil(t, "a pane that only blinks its cursor leaves working", 4*stall+5*time.Second, func() (bool, string) {
				st = readAgentState(t, base, "stall", "AGENTPANE")
				return st.State != "working", fmt.Sprintf("state=%s source=%s", st.State, st.Source)
			})
			log.add("%-44s state=%s source=%s", "blink demoted", st.State, st.Source)
			if st.State == "none" || st.State == "" {
				t.Fatalf("the pane lost its agent instead of going quiet: %+v", st)
			}

			stayTrue(t, "a blink does not take the quiet pane back to working", 2*stall, func() (bool, string) {
				st := readAgentState(t, base, "stall", "AGENTPANE")
				if st.State == "working" {
					log.add("%-44s state=%s source=%s", "blink resumed working", st.State, st.Source)
				}
				return st.State != "working", fmt.Sprintf("state=%s source=%s", st.State, st.Source)
			})
			log.add("%-44s for %s", "blink stayed quiet", 2*stall)
		})
	}
}
