//go:build unix

package herdrplugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func spawnManifest(grants string) string {
	return `schema = 1
id = "t.spawn"
name = "Spawn"
version = "1.0.0"

[permissions]
grants = [` + grants + `]

[[process]]
id = "hook"
run = "spawn"
command = ["sh", "hook.sh"]
`
}

func TestSpawnNeedsAdmin(t *testing.T) {
	if _, perr := parseNative([]byte(spawnManifest(`"read"`)), t.TempDir()); perr == nil || !strings.Contains(perr.Msg, "admin") {
		t.Fatalf("a spawn hook without the admin grant parsed: %v", perr)
	}
	p, perr := parseNative([]byte(spawnManifest(`"admin"`)), t.TempDir())
	if perr != nil {
		t.Fatal(perr.Msg)
	}
	if len(p.Spawn) != 1 || !slices.Equal(p.Spawn[0].Command, []string{"sh", "hook.sh"}) {
		t.Fatalf("spawn = %+v", p.Spawn)
	}
	if !slices.ContainsFunc(RunsLines(p), func(l string) bool { return strings.HasPrefix(l, "spawn") }) {
		t.Fatalf("the approval text does not show the spawn hook: %q", RunsLines(p))
	}
	before := TrustHash("src", p, p.Grants)
	p.Spawn[0].Command = []string{"sh", "other.sh"}
	if TrustHash("src", p, p.Grants) == before {
		t.Fatal("the trust hash does not cover the spawn hook")
	}
}

func spawnPlugin(t *testing.T, script string) *Plugin {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hook.sh"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Plugin{PluginID: "t.spawn", PluginRoot: dir}
}

func TestRunSpawnReadsTheChange(t *testing.T) {
	p := spawnPlugin(t, `read -r plan; case "$plan" in *'"pane_id":"w1"'*) ;; *) exit 3;; esac
printf '{"program":"/bin/zsh","args":["-x"],"env":{"A":"1"},"unset":["B"]}'
`)
	ch, err := RunSpawn(context.Background(), p, []string{"sh", "hook.sh"}, nil, SpawnPlan{Program: "/bin/sh", PaneID: "w1"})
	if err != nil {
		t.Fatal(err)
	}
	if ch.Program == nil || *ch.Program != "/bin/zsh" || ch.Args == nil || !slices.Equal(*ch.Args, []string{"-x"}) || ch.Env["A"] != "1" || !slices.Equal(ch.Unset, []string{"B"}) {
		t.Fatalf("change = %+v", ch)
	}
	empty, err := RunSpawn(context.Background(), spawnPlugin(t, "cat >/dev/null\n"), []string{"sh", "hook.sh"}, nil, SpawnPlan{})
	if err != nil || empty.Program != nil || empty.Env != nil {
		t.Fatalf("empty output changed the spawn: %+v %v", empty, err)
	}
	if _, err := RunSpawn(context.Background(), spawnPlugin(t, "echo not json\n"), []string{"sh", "hook.sh"}, nil, SpawnPlan{}); err == nil {
		t.Fatal("output that is not JSON was accepted")
	}
}

func TestRunSpawnKillsASlowHook(t *testing.T) {
	p := spawnPlugin(t, "sleep 30 &\necho $! >\"$PWD/pid\"\nwait\n")
	ctx, cancel := context.WithTimeout(context.Background(), SpawnLimit)
	defer cancel()
	start := time.Now()
	_, err := RunSpawn(ctx, p, []string{"sh", "hook.sh"}, nil, SpawnPlan{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("the slow hook held the spawn for %s", took)
	}
	b, _ := os.ReadFile(filepath.Join(p.PluginRoot, "pid"))
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("no pid: %q", b)
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("the child %d of the slow hook still runs", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSpawnChangeApply(t *testing.T) {
	var total SpawnChange
	a, b := "a", "b"
	total.Apply(SpawnChange{Program: &a, Env: map[string]string{"X": "1", "Y": "1"}})
	total.Apply(SpawnChange{Program: &b, Unset: []string{"X"}, Env: map[string]string{"Y": "2"}})
	total.Apply(SpawnChange{Env: map[string]string{"Z": "3"}})
	if *total.Program != "b" || total.Env["Y"] != "2" || total.Env["Z"] != "3" || total.Env["X"] != "" || !slices.Equal(total.Unset, []string{"X"}) {
		t.Fatalf("total = %+v", total)
	}
}
