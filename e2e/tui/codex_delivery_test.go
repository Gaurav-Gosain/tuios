package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newCodexBox(t *testing.T, screen string) (string, string) {
	t.Helper()
	base := t.TempDir()
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	if err := os.Symlink(shell, filepath.Join(base, "codex")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", base+string(os.PathListSeparator)+os.Getenv("PATH"))
	killDaemon(t, base)
	mustCLI(t, base, "new", "crew", "--detach")
	script := filepath.Join(base, "box.sh")
	body := `stty raw -echo
printf '\033[?2004h\033[2J\033[H` + screen + `'
IFS= read -r -d '~' start
IFS= read -r -d '~' end
printf '\033[2J\033[H› check the build\r\n  ? for shortcuts'
for ((i=0;i<$1;i++)); do
 IFS= read -r -N 1 c
 [[ "$c" == $'\r' || "$c" == $'\n' ]] || exit 1
done
[[ "$start" == $'\033[200' && "$end" == $'check the build\033[201' ]] || exit 1
printf '\033[2J\033[Hreceived check the build\r\n• Working (2s • esc to interrupt)\r\n›\r\n  ? for shortcuts'
cat >/dev/null
`
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return base, script
}

func startCodexBox(t *testing.T, screen string, enters int) {
	t.Helper()
	base, script := newCodexBox(t, screen)
	out, err := tuiosCLI(t, base, "start-agent", "codex "+script+" "+strconv.Itoa(enters), "-s", "crew", "--name", "worker", "--prompt", "check the build", "--ready-timeout", "12000", "--json")
	var res struct {
		Status string `json:"prompt_status"`
	}
	capture, _ := tuiosCLI(t, base, "capture-pane", "-s", "crew", "-w", "worker")
	if err != nil || json.Unmarshal([]byte(out), &res) != nil || res.Status != "sent" || !strings.Contains(capture, "check the build") || !strings.Contains(capture, "received") {
		t.Fatalf("start-agent: %v\n%s\n%s", err, out, capture)
	}
}

func TestStartCodexRetriesEnter(t *testing.T) {
	startCodexBox(t, `› Ask Codex to do anything\r\n  ? for shortcuts`, 3)
}

func TestQueuedPromptAfterCodexReset(t *testing.T) {
	base, script := newCodexBox(t, `■ You’ve hit your usage limit.\r\n› Ask Codex to do anything\r\n  ? for shortcuts`)
	mustCLI(t, base, "new-window", "worker", "-s", "crew", "--", "codex", script, "1")
	screen := func() string { out, _ := tuiosCLI(t, base, "capture-pane", "-s", "crew", "-w", "worker"); return out }
	waitUntil(t, "Codex shows the limit", uiTimeout, func() (bool, string) { s := screen(); return strings.Contains(s, "usage limit"), s })
	reset := time.Now().Add(3 * time.Second).Truncate(time.Second)
	mustCLI(t, base, "set-agent-state", "-s", "crew", "-w", "worker", "errored", "--harness", "codex", "--message", "Usage limit reached. Try again at "+reset.Format(time.RFC3339))
	mustCLI(t, base, "queue", "-s", "crew", "-w", "worker", "check the build")
	waitUntil(t, "Codex receives the message after the reset", 15*time.Second, func() (bool, string) {
		s := screen()
		if time.Now().Before(reset) && strings.Contains(s, "check the build") {
			t.Fatalf("early delivery: %s", s)
		}
		return strings.Contains(s, "received check the build"), s
	})
}

func TestStartCodexWithRecap(t *testing.T) {
	startCodexBox(t, `  Your 2026 Codex Recap\r\n› 1. Watch now\r\n  2. Don’t ask again for 2026\r\n  ↑↓ choose · enter select · esc dismiss · type to continue\r\n› Ask Codex to do anything\r\n  ? for shortcuts`, 1)
}
