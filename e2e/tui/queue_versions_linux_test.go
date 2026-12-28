package tuie2e

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodexQueueHandoffVersions(t *testing.T) {
	testCodexQueueHandoff(t, "")
}

func TestQueueNoticePending(t *testing.T) {
	testCodexQueueHandoff(t, "pending")
}

func TestQueueNoticeReleased(t *testing.T) {
	testCodexQueueHandoff(t, "released")
}

func testCodexQueueHandoff(t *testing.T, scenario string) {
	old := os.Getenv("TUIOS_E2E_OLD_BIN")
	if old == "" {
		t.Skip("set TUIOS_E2E_OLD_BIN to a v5 binary without queue receipts")
	}
	requireReal(t, "live upgrade execs another binary")
	old, err := filepath.Abs(old)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	t.Setenv("PATH", base+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := strings.Replace(crashingCodex, `*'"method":"turn/start"'*)`, `*'"method":"turn/start"'*)
    echo "$line" >> "$here/requests"
    case "$line" in
    *hold-first*) while [ ! -f "$here/release" ]; do sleep .05; done ;;
    *hold-ticket*) while [ ! -f "$here/accept" ]; do sleep .05; done ;;
    esac`, 1)
	writeScript(t, base, "codex", strings.TrimPrefix(script, "#!/bin/sh\n"))
	killDaemon(t, base)
	if out, err := tuiosCLIBinEnv(t, old, base, nil, "start-server"); err != nil {
		t.Fatalf("start: %v %s", err, out)
	}
	const sess = "crew"
	newCommandWindow(t, base, sess, "lead", false, "sleep", "600")
	start := func(name string) {
		t.Helper()
		mustCLI(t, base, "start-agent", "codex", "--protocol", "codex", "-s", sess, "--name", name, "--cwd", base)
		waitCapture(t, base, sess, name, "connected to codex")
	}
	switchTo := func(bin string) {
		t.Helper()
		before := helloImage(t, base)
		pids := panePIDs(t, base, sess)
		if _, out, err := daemonUpgrade(t, base, bin); err != nil {
			t.Fatalf("upgrade: %v %s", err, out)
		}
		after := awaitNewImage(t, base, before, 20*time.Second)
		got, err := os.Stat(fmt.Sprintf("/proc/%d/exe", after.PID))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.Stat(bin)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(got, want) || before.PID != after.PID || !maps.Equal(pids, panePIDs(t, base, sess)) {
			t.Fatalf("wrong daemon or pane after upgrade to %s", bin)
		}
		t.Logf("switched to %s with daemon %d and panes %v", bin, after.PID, pids)
	}
	refuse := func() {
		t.Helper()
		before := helloImage(t, base)
		_, out, err := daemonUpgrade(t, base, old)
		t.Logf("base downgrade: %v %s", err, out)
		if err == nil || !strings.Contains(out, "Codex queue receipts") || helloImage(t, base) != before {
			t.Fatalf("unsafe downgrade: %v %s", err, out)
		}
	}
	requests := func() string {
		b, _ := os.ReadFile(filepath.Join(base, "requests"))
		return string(b)
	}
	release := func(name string) {
		if err := os.WriteFile(filepath.Join(base, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	queue := func(name, text string) string {
		res := mustCall(t, base, "queue-prompt", map[string]string{"session": sess, "window": name, "text": text})
		return res["id"].(string)
	}
	start("legacy")
	if scenario != "" {
		first := queue("legacy", "hold-first")
		waitTextOf(t, "old adapter started", uiTimeout, requests, func(s string) bool { return strings.Contains(s, "hold-first") })
		second := queue("legacy", "queue-next")
		if first == second {
			t.Fatal("duplicate prompt ID")
		}
		inbox := func() string { return mustCLI(t, base, "list-attention", "--json") }
		check := func(phase string, released bool) {
			t.Helper()
			if released {
				waitTextOf(t, "follower started once", uiTimeout, requests, func(s string) bool { return strings.Contains(s, "queue-next") })
				waitTextOf(t, "follower left queue", uiTimeout, func() string { return mustCLI(t, base, "queue", "ls", "-s", sess, "--json") }, func(s string) bool { return !strings.Contains(s, second) })
			}
			got := inbox()
			rows := mustCall(t, base, "list-queued", map[string]string{"session": sess, "window": "legacy"})
			t.Logf("%s first=%s second=%s inbox=%s queue=%v starts=%s", phase, first, second, got, rows, requests())
			if strings.Count(got, "Check the conversation") != 1 {
				t.Errorf("%s: missing or duplicate warning", phase)
			}
			entries, _ := rows["entries"].([]any)
			if released && len(entries) != 0 || !released && (len(entries) != 1 || entries[0].(map[string]any)["id"] != second || !strings.Contains(fmt.Sprint(entries[0]), "queue-next")) {
				t.Fatalf("%s: wrong follower", phase)
			}
			if starts := requests(); strings.Count(starts, "hold-first") != 1 || (released && strings.Count(starts, "queue-next") != 1) || (!released && strings.Contains(starts, "queue-next")) {
				t.Fatalf("%s: wrong starts", phase)
			}
		}
		switchTo(tuiosBin)
		check("first switch, before release", false)
		if bin := os.Getenv("TUIOS_RECEIPTS_BIN"); bin != "" {
			before := helloImage(t, base)
			_, log, err := daemonUpgrade(t, base, bin)
			t.Logf("receipt-only reader: %v %s", err, log)
			if err == nil || !strings.Contains(log, "cannot keep a Codex warning") || helloImage(t, base) != before {
				t.Fatal("unsafe reader accepted")
			}
			check("after refusal", false)
		}
		if scenario == "pending" {
			switchTo(copyTuios(t))
			check("second switch, before release", false)
		}
		release("release")
		check("after release", true)
		if scenario == "released" {
			switchTo(copyTuios(t))
			check("second switch, after release", true)
		}
		return
	}
	mustCLI(t, base, "send-text", "-s", sess, "-w", "legacy", "hold-first\n")
	waitTextOf(t, "old adapter started", uiTimeout, requests, func(s string) bool { return strings.Contains(s, "hold-first") })
	id := queue("legacy", "keep-unsent")
	switchTo(tuiosBin)
	refuse()
	rows := mustCall(t, base, "list-queued", map[string]string{"session": sess, "window": "legacy"})
	entries, _ := rows["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["id"] != id || !strings.Contains(fmt.Sprint(entries[0]), "keep-unsent") {
		t.Fatalf("lost queued ID %s: %v", id, rows)
	}
	mustCall(t, base, "cancel-queued", map[string]string{"session": sess, "id": id})
	release("release")
	waitCapture(t, base, sess, "legacy", "type a prompt")
	switchTo(old)
	mustCLI(t, base, "send-text", "-s", sess, "-w", "legacy", "after-return\n")
	waitTextOf(t, "adapter after downgrade", uiTimeout, requests, func(s string) bool { return strings.Contains(s, "after-return") })
	switchTo(tuiosBin)
	start("current")
	ticket := queue("current", "hold-ticket")
	waitTextOf(t, "pending turn", uiTimeout, requests, func(s string) bool { return strings.Contains(s, "hold-ticket") })
	refuse()
	release("accept")
	waitTextOf(t, "receipt after refused downgrade", uiTimeout, func() string {
		out, _ := tuiosCLI(t, base, "read-agent", "-s", sess, "-w", "current", "--answer-to", ticket, "--json")
		return out
	}, func(s string) bool {
		var answer toldAgent
		return json.Unmarshal([]byte(s), &answer) == nil && answer.Prompt.ID == ticket && answer.Prompt.Taken && len(answer.Turns) == 1 && answer.Turns[0].Question == "hold-ticket"
	})
	if got := requests(); strings.Count(got, "hold-first") != 1 || strings.Count(got, "after-return") != 1 || strings.Count(got, "hold-ticket") != 1 || strings.Contains(got, "keep-unsent") {
		t.Fatalf("wrong requests: %s", got)
	}
}
