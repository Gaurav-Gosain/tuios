package tuie2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const spawnHookScript = `O='%OUT%'
if [ -e "$O/slow" ]; then
	echo $$ >"$O/pid"
	exec sleep 30
fi
cat >"$O/plan.json"
printf '{"env":{"HOOKED":"yes","TUIOS_PANE_ID":"stolen"},"unset":["DROPME"],"cwd":"%s"}\n' "$O/dest"
`

func spawnHookLine(t *testing.T, base, sess string) (string, time.Duration) {
	t.Helper()
	start := time.Now()
	id, err := tuiosOut(base, "new-window", "-s", sess, "--print-id")
	took := time.Since(start)
	if err != nil {
		t.Fatalf("new-window: %v\n%s", err, id)
	}
	out := siRunOK(t, base, sess, strings.TrimSpace(id), `printf 'H=%s D=%s W=%s P=%s\n' "${HOOKED-unset}" "${DROPME-unset}" "$(basename "$PWD")" "$TUIOS_PANE_ID"`)
	at := strings.LastIndex(out, "H=")
	if at < 0 {
		t.Fatalf("the pane printed no H= line:\n%s", out)
	}
	return strings.TrimSpace(out[at:]), took
}

// TestSpawnHookChangesTheShell links a plugin with a spawn hook and opens
// shell panes on a daemon that keeps a bash warm.
//
// How it could pass wrongly, and what holds each case:
//   - A warm shell could skip the hook: the pane must print HOOKED=yes and
//     start in the folder the hook gave.
//   - The hook could take over the pane identity: TUIOS_PANE_ID must not be
//     the value the hook gave.
//   - A slow hook could hold the pane: with a hook that sleeps 30 s, the
//     pane must open within 3 s, without the change, the daemon log must
//     say why, and the hook process must be gone.
func TestSpawnHookChangesTheShell(t *testing.T) {
	requireReal(t, "reads the variables of real shells")
	bash := needTool(t, "bash")
	const sess = "spawnhook"
	base := siSession(t, sess, bash, "\n[shell]\nwarm_shells = 1\n", map[string]string{
		".bashrc": "PS1='hook$ '\n",
	}, func(string) []string { return []string{"DROPME=here"} })
	out := t.TempDir()
	if err := os.Mkdir(filepath.Join(out, "dest"), 0o700); err != nil {
		t.Fatal(err)
	}
	plug := filepath.Join(t.TempDir(), "plug")
	if err := os.MkdirAll(plug, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `schema = 1
id = "e2e.spawn"
name = "Spawn hook"
version = "1.0.0"
platforms = ["linux", "macos"]

[permissions]
grants = ["admin"]

[[process]]
id = "hook"
run = "spawn"
command = ["sh", "hook.sh"]
`
	if err := os.WriteFile(filepath.Join(plug, "tuios-plugin.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plug, "hook.sh"), []byte(strings.ReplaceAll(spawnHookScript, "%OUT%", out)), 0o644); err != nil {
		t.Fatal(err)
	}
	if o, err := tuiosCLI(t, base, "plugins", "link", plug, "--enable"); err != nil {
		t.Fatalf("link: %v\n%s", err, o)
	}
	o, err := tuiosCLI(t, base, "plugins", "approve", "e2e.spawn", "--grant", "admin", "--yes")
	if err != nil || !strings.Contains(o, "spawn") {
		t.Fatalf("approve: %v, want the approval to show the spawn hook\n%s", err, o)
	}

	for i := range 2 {
		got, _ := spawnHookLine(t, base, sess)
		if !strings.HasPrefix(got, "H=yes D=unset W=dest P=") || strings.HasSuffix(got, "P=stolen") {
			t.Fatalf("ASSERTION: pane %d did not get the change of the hook: %s", i, got)
		}
	}
	plan, _ := os.ReadFile(filepath.Join(out, "plan.json"))
	if !strings.Contains(string(plan), `"program":`) || !strings.Contains(string(plan), `"session":"spawnhook"`) {
		t.Fatalf("ASSERTION: the hook read no plan: %s", plan)
	}

	if err := os.WriteFile(filepath.Join(out, "slow"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pid := 0
	for try := 0; try < 10 && pid == 0; try++ {
		got, took := spawnHookLine(t, base, sess)
		if !strings.HasPrefix(got, "H=unset D=here") {
			t.Fatalf("ASSERTION: a slow hook changed the pane: %s", got)
		}
		if took > 3*time.Second {
			t.Fatalf("ASSERTION: a slow hook held the pane for %s", took)
		}
		b, _ := os.ReadFile(filepath.Join(out, "pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	logText, _ := os.ReadFile(daemonLogOf(t, base))
	if !strings.Contains(string(logText), "the spawn hook of e2e.spawn took longer than 200ms") {
		t.Fatalf("ASSERTION: the daemon log does not name the slow hook:\n%s", daemonLogTail(base, 30))
	}
	if pid == 0 {
		t.Fatal("no slow hook wrote its pid in 10 panes")
	}
	waitUntil(t, "the slow hook to end", 2*time.Second, func() (bool, string) {
		return syscall.Kill(pid, 0) != nil, "pid " + strconv.Itoa(pid) + " still runs"
	})
}
