package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// How the pane log tests could pass wrongly, written down before the code:
//   - The log could hold the screen text and not the bytes. The pane prints
//     SGR colour codes, and the file must hold the ESC bytes and the CR the
//     terminal adds.
//   - The cap could stop the log, or let a file grow past it. Each full file
//     must be exactly the cap, and the files read oldest first must give back
//     every byte the pane printed, in order.
//   - Rotation could keep every old file. With keep 2, a third rotation must
//     drop the oldest.
//   - The file could be readable by others. It must be mode 0600.
//   - Stop could leave the file open or the pane still marked. After stop the
//     list is empty, list-windows says no logging, and output after the stop
//     is not in the file.
//   - The title badge could come from a flag the client set itself and never
//     hear that the log ended. The badge must go when the key stops the log,
//     and must be on the logged pane only.
//   - The palette row could open the keybind manager and change nothing. The
//     daemon's list must show the log after enter on the row.
//   - The tmux shim could answer pipe-pane and do nothing, as it did before.
//     The command must get the bytes the pane prints, and -o must toggle the
//     pipe off.
//   - A stopped pipe could leave its command running. The command's pid must
//     end after the toggle.
//   - -I could be ignored. The command's output must reach the program in the
//     pane as typed input.
//
// The artifacts are the log files themselves, a listing of them and the frames
// with and without the badge.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Pane logs and pipe-pane"):
// a write that never rotates, a rotation that deletes the full file, a write
// that drops ESC bytes, a title with no badge, a shim with no pipe-pane, and a
// stop that leaves the command running. Each fails one of the tests below.

const paneLogSession = "e2e-pane-log"

type paneLogListing struct {
	Pipes []struct {
		Window string `json:"window"`
		Path   string `json:"path"`
		Kind   string `json:"kind"`
	} `json:"pipes"`
}

func paneLogList(t *testing.T, base string) paneLogListing {
	t.Helper()
	out, err := tuiosCLI(t, base, "pipe-pane", "--list", "--json")
	if err != nil {
		t.Fatalf("pipe-pane --list: %v\n%s", err, out)
	}
	var l paneLogListing
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatalf("pipe-pane --list json: %v\n%s", err, out)
	}
	return l
}

func loggingPanes(t *testing.T, base, session string) map[string]bool {
	t.Helper()
	out, err := tuiosCLI(t, base, "list-windows", "-s", session, "--json")
	if err != nil {
		t.Fatalf("list-windows: %v\n%s", err, out)
	}
	var listing struct {
		Windows []struct {
			ID      string `json:"window_id"`
			Logging bool   `json:"logging"`
		} `json:"windows"`
	}
	if err := json.Unmarshal([]byte(out), &listing); err != nil {
		t.Fatalf("list-windows json: %v: %s", err, out)
	}
	got := map[string]bool{}
	for _, w := range listing.Windows {
		got[w.ID] = w.Logging
	}
	return got
}

func readFileOr(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// TestPipePaneLogsRawBytesWithACapAndRotation logs a pane to a file with a
// 4096 byte cap and two old files kept, from the CLI. The file holds the raw
// bytes, each full file is the cap, the files together give back the whole
// output in order, a third rotation drops the oldest file, and stop ends the
// log at once.
func TestPipePaneLogsRawBytesWithACapAndRotation(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start-server: %v\n%s", err, out)
	}
	art := artifactDir(t)
	logPath := filepath.Join(art, "pane.log")
	for _, p := range []string{logPath, logPath + ".1", logPath + ".2", logPath + ".3"} {
		_ = os.Remove(p)
	}
	red := `while read l; do printf '\033[31mgot-%s\033[0m\n' "$l"; done`
	pane := newCommandWindow(t, base, paneLogSession, "logged", false, "sh", "-c", red)
	other := newCommandWindow(t, base, paneLogSession, "plain", false, "sh", "-c", red)
	cli := func(args ...string) string {
		t.Helper()
		out, err := tuiosCLI(t, base, args...)
		if err != nil {
			t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	send := func(text string) {
		t.Helper()
		_ = mustCall(t, base, "send-text", map[string]any{"session": paneLogSession, "window": pane, "text": text + "\n"})
	}
	defer func() {
		var b strings.Builder
		for _, p := range []string{logPath + ".2", logPath + ".1", logPath} {
			fi, err := os.Stat(p)
			if err != nil {
				fmt.Fprintf(&b, "%s: %v\n", filepath.Base(p), err)
				continue
			}
			fmt.Fprintf(&b, "%s: %d bytes, mode %s\n", filepath.Base(p), fi.Size(), fi.Mode().Perm())
		}
		_ = os.WriteFile(filepath.Join(art, "files.txt"), []byte(b.String()), 0o644)
	}()

	cli("pipe-pane", "-s", paneLogSession, "-w", pane, "-f", logPath, "--max-size", "4096", "--keep", "2")
	if fi, err := os.Stat(logPath); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the log file: want mode 0600, got %v %v", fi, err)
	}
	if out, err := tuiosCLI(t, base, "pipe-pane", "-s", paneLogSession, "-w", pane, "-o", "-f", logPath+".x"); err != nil {
		t.Fatalf("pipe-pane -o on a logged pane: want the toggle, got %v\n%s", err, out)
	}
	if l := paneLogList(t, base); len(l.Pipes) != 0 {
		t.Fatalf("pipe-pane -o on a logged pane must end the log and start none, the list says %v", l.Pipes)
	}
	if _, err := os.Stat(logPath + ".x"); err == nil {
		t.Fatalf("pipe-pane -o on a logged pane made the new file")
	}
	cli("pipe-pane", "-s", paneLogSession, "-w", pane, "-f", logPath, "--max-size", "4096", "--keep", "2")
	l := paneLogList(t, base)
	if len(l.Pipes) != 1 || l.Pipes[0].Window != pane || l.Pipes[0].Path != logPath || l.Pipes[0].Kind != "file" {
		t.Fatalf("pipe-pane --list: want one file log of %s to %s, got %+v", pane, logPath, l.Pipes)
	}
	if got := loggingPanes(t, base, paneLogSession); !got[pane] || got[other] {
		t.Fatalf("list-windows: want logging on %s only, got %v", pane, got)
	}

	send("hello")
	waitHandoffPane(t, base, paneLogSession, pane, regexp.MustCompile(`^got-hello`), shellTimeout)
	waitUntil(t, "the log holds the first line", shellTimeout, func() (bool, string) {
		s := readFileOr(logPath)
		return strings.Contains(s, "got-hello"), s
	})
	wantFirst := "\x1b[31mgot-hello\x1b[0m\r\n"
	if s := readFileOr(logPath); !strings.Contains(s, wantFirst) {
		t.Fatalf("the log must hold the raw bytes %q, it holds %q", wantFirst, s)
	}

	var lines []string
	for i := range 5 {
		line := strconv.Itoa(i) + strings.Repeat(string(rune('a'+i)), 999)
		lines = append(lines, line)
		send(line)
		waitHandoffPane(t, base, paneLogSession, pane, regexp.MustCompile(`^got-`+line[:20]), shellTimeout)
	}
	tail := "got-" + lines[4] + "\x1b[0m\r\n"
	var all string
	waitUntil(t, "the log rotates and holds the last line", shellTimeout, func() (bool, string) {
		all = readFileOr(logPath+".2") + readFileOr(logPath+".1") + readFileOr(logPath)
		return strings.HasSuffix(all, tail), strconv.Itoa(len(all)) + " bytes"
	})
	for _, p := range []string{logPath + ".2", logPath + ".1"} {
		fi, err := os.Stat(p)
		if err != nil || fi.Size() != 4096 {
			t.Fatalf("the full file %s: want exactly 4096 bytes, got %v %v", filepath.Base(p), fi, err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("the old file %s: want mode 0600, got %v", filepath.Base(p), fi.Mode().Perm())
		}
	}
	if fi, err := os.Stat(logPath); err != nil || fi.Size() > 4096 {
		t.Fatalf("the current file: want at most 4096 bytes, got %v %v", fi, err)
	}
	pos := strings.Index(all, wantFirst)
	if pos < 0 {
		t.Fatalf("the files read oldest first lost the first line")
	}
	for _, line := range lines {
		next := strings.Index(all[pos:], "got-"+line+"\x1b[0m\r\n")
		if next < 0 {
			t.Fatalf("the files read oldest first lost or cut the line that starts %q", line[:10])
		}
		pos += next
	}

	send(strings.Repeat("y", 1000))
	send(strings.Repeat("z", 1000))
	waitUntil(t, "a third rotation", shellTimeout, func() (bool, string) {
		s := readFileOr(logPath)
		return strings.Contains(readFileOr(logPath+".1")+s, "got-"+strings.Repeat("z", 1000)), strconv.Itoa(len(s)) + " bytes"
	})
	if _, err := os.Stat(logPath + ".3"); err == nil {
		t.Fatalf("keep 2 kept a third old file")
	}
	if s := readFileOr(logPath + ".2"); strings.Contains(s, wantFirst) {
		t.Fatalf("the oldest file was not dropped: .2 still holds the first line")
	}

	out := cli("pipe-pane", "-s", paneLogSession, "-w", pane, "--json")
	if !strings.Contains(out, logPath) {
		t.Fatalf("pipe-pane with no target must stop the log and name its file, got %s", out)
	}
	if l := paneLogList(t, base); len(l.Pipes) != 0 {
		t.Fatalf("after stop the list must be empty, got %+v", l.Pipes)
	}
	if got := loggingPanes(t, base, paneLogSession); got[pane] {
		t.Fatalf("list-windows after stop: want no logging, got %v", got)
	}
	before := readFileOr(logPath)
	send("after-stop")
	waitHandoffPane(t, base, paneLogSession, pane, regexp.MustCompile(`^got-after-stop`), shellTimeout)
	stayTrue(t, "output after stop stays out of the file", 300*time.Millisecond, func() (bool, string) {
		s := readFileOr(logPath)
		return s == before && !strings.Contains(s, "after-stop"), s
	})
}

// TestPaneLogKeyMarksTheTitle logs the focused pane with the leader key and
// with the palette row, into the folder the config names. The pane title
// carries the log badge while it logs and loses it when the key stops the log.
func TestPaneLogKeyMarksTheTitle(t *testing.T) {
	base := t.TempDir()
	logs := filepath.Join(base, "pane-logs")
	writeConfig(t, base, "[daemon]\npane_log_dir = "+strconv.Quote(logs)+"\n")
	term := attachClientIn(t, base, nil)
	const sess = "e2e-ctrlp"
	badge := func(s tuitest.Screen) bool { return strings.Contains(s.Text(), paneLogBadge) }
	if badge(term.Screen()) {
		t.Fatalf("the title shows the log badge on a pane nobody logs:\n%s", term.Snapshot())
	}
	saveFrame(t, term, "pane-log-before")

	if err := term.SendKeys(tuitest.Ctrl('b'), "t", "o"); err != nil {
		t.Fatalf("send leader t o: %v", err)
	}
	if err := term.WaitFor(badge, uiTimeout); err != nil {
		t.Fatalf("the title shows no log badge after leader t o: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "pane-log-on")
	l := paneLogList(t, base)
	if len(l.Pipes) != 1 || filepath.Dir(l.Pipes[0].Path) != logs || l.Pipes[0].Kind != "file" {
		t.Fatalf("leader t o: want one file log in %s, got %+v", logs, l.Pipes)
	}
	logPath := l.Pipes[0].Path
	if _, err := tuiosCLI(t, base, "send-text", "-s", sess, "echo key-$((40+2))\n"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the key's log holds the output", shellTimeout, func() (bool, string) {
		s := readFileOr(logPath)
		return strings.Contains(s, "key-42"), s
	})

	if err := term.SendKeys(tuitest.Ctrl('b'), "t", "o"); err != nil {
		t.Fatalf("send leader t o again: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !badge(s) }, uiTimeout); err != nil {
		t.Fatalf("the log badge stays after the key stopped the log: %v\n%s", err, term.Snapshot())
	}
	if l := paneLogList(t, base); len(l.Pipes) != 0 {
		t.Fatalf("the second leader t o must stop the log, the list says %+v", l.Pipes)
	}
	saveFrame(t, term, "pane-log-off")

	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatalf("open palette: %v", err)
	}
	waitPaletteOpen(t, term, "before the pane log row")
	if err := term.Type("#toggle_pane_log"); err != nil {
		t.Fatalf("type the token query: %v", err)
	}
	if err := term.WaitForText("toggle_pane_log", uiTimeout); err != nil {
		t.Fatalf("the palette found no toggle_pane_log row: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("run the row: %v", err)
	}
	waitPaletteClosed(t, term, "after enter on the pane log row")
	if err := term.WaitFor(badge, uiTimeout); err != nil {
		t.Fatalf("the palette row did not start the log: %v\n%s", err, term.Snapshot())
	}
	if l := paneLogList(t, base); len(l.Pipes) != 1 {
		t.Fatalf("the palette row: want one log, got %+v", l.Pipes)
	}
	if out, err := tuiosCLI(t, base, "pipe-pane", "-s", sess); err != nil {
		t.Fatalf("pipe-pane stop: %v\n%s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !badge(s) }, uiTimeout); err != nil {
		t.Fatalf("the log badge stays after a stop from the CLI: %v\n%s", err, term.Snapshot())
	}
	alive(t, term, "after the pane log key")
}

const paneLogBadge = "[log]"

// TestTmuxShimPipePaneRunsTheCommand drives tmux pipe-pane through the shim
// from a script in a pane: -o starts a command that gets the pane's output,
// -o again stops it and ends the command, and -I types the command's output
// into the pane.
func TestTmuxShimPipePaneRunsTheCommand(t *testing.T) {
	term, base := attachClientBase(t)
	out := filepath.Join(base, "piped")
	pidFile := filepath.Join(base, "pipe-pid")
	script := filepath.Join(base, "pipe.sh")
	body := strings.Join([]string{
		"set -e",
		"tmux pipe-pane -o 'echo $$ > " + pidFile + "; exec cat >> " + out + "'",
		"echo pipe-on-$((1+1))",
		"for i in $(seq 1 100); do grep -q pipe-on-2 " + out + " 2>/dev/null && break; sleep 0.1; done",
		"tmux pipe-pane -o 'cat >> " + out + "'",
		"echo pipe-off-$((2+2))",
		"tmux pipe-pane -I \"echo typed-\\$((3+4))\"",
		"read line",
		"echo read-$line",
		"echo SHIM_DONE",
	}, "\n") + "\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	line := tuiosBin + " tmux-shim -- sh " + script + ` || echo SHIM_"FAILED"` + "\n"
	if o, err := tuiosCLI(t, base, "send-text", "-s", "e2e-ctrlp", line); err != nil {
		t.Fatalf("send-text: %v\n%s", err, o)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "SHIM_DONE") || strings.Contains(s.Text(), "SHIM_FAILED")
	}, shellTimeout); err != nil {
		t.Fatalf("the script under the shim never finished: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "tmux-shim-pipe-pane")
	if strings.Contains(term.Screen().Text(), "SHIM_FAILED") {
		t.Fatalf("the script under the shim failed; the pipe wrote %q\n%s", readFileOr(out), term.Snapshot())
	}
	got := readFileOr(out)
	if !strings.Contains(got, "pipe-on-2") {
		t.Fatalf("the piped command never got the pane's output: %q", got)
	}
	if strings.Contains(got, "pipe-off-4") {
		t.Fatalf("pipe-pane -o on a piped pane did not stop the pipe: %q", got)
	}
	if !strings.Contains(term.Screen().Text(), "read-typed-7") {
		t.Fatalf("pipe-pane -I did not type the command's output into the pane:\n%s", term.Snapshot())
	}
	pid, err := strconv.Atoi(strings.TrimSpace(readFileOr(pidFile)))
	if err != nil || pid <= 0 {
		t.Fatalf("the piped command wrote no pid: %q", readFileOr(pidFile))
	}
	waitUntil(t, "the stopped pipe's command ends", shellTimeout, func() (bool, string) {
		p, err := os.FindProcess(pid)
		return err != nil || p.Signal(syscall.Signal(0)) != nil, "pid " + strconv.Itoa(pid) + " still runs"
	})
	if l := paneLogList(t, base); len(l.Pipes) != 0 {
		t.Fatalf("the -I pipe must end with its command, the list says %+v", l.Pipes)
	}
	alive(t, term, "after tmux pipe-pane through the shim")
}
