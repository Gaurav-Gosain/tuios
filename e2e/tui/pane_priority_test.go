package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// TestNewPaneStartsAtNormalPriority starts a daemon at a higher priority
// than the normal one and opens a pane. The pane's program must start at the
// normal priority, and the daemon must keep its own.
//
// Raising a priority needs privileges, so the rig shifts the baseline
// instead. From the test's own nice N, the pane_nice knob makes N+4 the
// normal priority, and the daemon runs at N+2, which is higher. Without the
// reset, the pane inherits N+2.
func TestNewPaneStartsAtNormalPriority(t *testing.T) {
	requireReal(t, "OS process priority")
	if runtime.GOOS == "windows" {
		t.Skip("the test reads nice values, which Windows does not have")
	}
	if _, err := exec.LookPath("nice"); err != nil {
		t.Skip("nice is not installed")
	}
	own, err := exec.Command("ps", "-o", "ni=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Fatalf("read the nice value of the test: %v", err)
	}
	ownNice, err := strconv.Atoi(strings.TrimSpace(string(own)))
	if err != nil {
		t.Fatalf("parse the nice value of the test %q: %v", own, err)
	}
	daemonNice, normalNice := ownNice+2, ownNice+4
	if normalNice > 19 {
		t.Skipf("the test runs at nice %d, which leaves no room for a lower priority", ownNice)
	}
	base := t.TempDir()
	killDaemon(t, base)

	env := append(cliEnv(base), testknob.Env+"=pane_nice="+strconv.Itoa(normalNice))
	start := exec.Command("nice", "-n", "2", tuiosBin, "new", "prio", "--detach")
	start.Dir = workDirIn(t, base)
	start.Env = env
	if out, err := start.CombinedOutput(); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}

	report := filepath.Join(base, "pane-nice")
	script := "printf '%s %s\\n' \"$(ps -o ni= -p $$ | tr -d ' ')\" \"$PPID\" > " + report + ".tmp && mv " + report + ".tmp " + report + "; sleep 900"
	if out, err := tuiosCLI(t, base, "new-window", "probe", "-s", "prio", "--no-focus", "--", "/bin/sh", "-c", script); err != nil {
		t.Fatalf("open the probe pane: %v\n%s", err, out)
	}

	var fields []string
	waitUntil(t, "the probe pane reports its nice value", 15*time.Second, func() (bool, string) {
		data, err := os.ReadFile(report)
		if err != nil {
			return false, err.Error()
		}
		fields = strings.Fields(string(data))
		return len(fields) == 2, string(data)
	})
	if got := fields[0]; got != strconv.Itoa(normalNice) {
		t.Fatalf("ASSERTION: the new pane runs at nice %s, want the normal %d (the daemon runs at %d)", got, normalNice, daemonNice)
	}

	if runtime.GOOS != "linux" {
		return
	}
	tasks, err := filepath.Glob(filepath.Join("/proc", fields[1], "task", "*", "stat"))
	if err != nil || len(tasks) == 0 {
		t.Fatalf("read the threads of daemon %s: %v", fields[1], err)
	}
	for _, task := range tasks {
		data, err := os.ReadFile(task)
		if err != nil {
			continue
		}
		stat := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
		if len(stat) < 17 {
			t.Fatalf("short stat line in %s: %q", task, data)
		}
		if got := stat[16]; got != strconv.Itoa(daemonNice) {
			t.Errorf("ASSERTION: daemon thread %s runs at nice %s, want its own %d", task, got, daemonNice)
		}
	}
}
