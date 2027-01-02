//go:build !windows

package tuie2e

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCodexStopAndQueue(t *testing.T) {
	s := newAnswerStage(t, "codex")
	s.tell("check the chart")
	s.waitState("working")
	stop := make(chan string, 1)
	go func() {
		out, err := tuiosCLI(t, s.base, "stop-turn", "-s", s.sess, "-w", s.win)
		if err != nil {
			out = err.Error() + out
		}
		stop <- strings.TrimSpace(out)
	}()
	s.waitState("idle", "done")
	got := s.call(2, "tell-agent", s.win, "check the coast", "--timeout", "1250")
	select {
	case early := <-stop:
		t.Fatalf("stop returned during cancellation: %s", early)
	default:
	}
	if got.Prompt.Status != "queued" {
		t.Fatalf("typed while cancelling: %+v", got)
	}
	s.press("C-g")
	if reply := <-stop; reply != "The turn stopped." {
		t.Fatalf("stop: %s", reply)
	}
	s.finish("Coast checked")
	s.expect(got.Prompt.ID, "answered", 0, "check the coast", "Coast checked", true)
	s.waitState("idle", "done")
	if _, err := os.Stat(filepath.Join(s.dir, "lost")); !os.IsNotExist(err) {
		t.Fatal("a message reached the cancelling pane")
	}
	checkCodexDrop(t, s)
}

func TestCodexStalledHead(t *testing.T) {
	s := newAnswerStage(t, "codex")
	s.tell("check the route")
	s.finish("Route checked")
	s.waitState("idle", "done")
	checkCodexDrop(t, s)
}

func checkCodexDrop(t *testing.T, s *answerStage) {
	t.Helper()
	path := filepath.Join(s.dir, "resume")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s.write("drop", "")
	head := s.call(3, "tell-agent", s.win, "check the pier", "--timeout", "15000")
	if head.Prompt.Status != "not-taken" || head.Prompt.Taken {
		t.Fatalf("lost prompt: %+v", head)
	}
	start := time.Now()
	out, err := tuiosCLI(t, s.base, "tell-agent", "-s", s.sess, s.win, "check the tides", "--timeout", "5000")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 || !strings.Contains(out, head.Prompt.ID) || !strings.Contains(out, "stalled") || !strings.Contains(out, "queue rm") || time.Since(start) >= 4*time.Second {
		t.Fatalf("no immediate diagnosis for %s: %v %s", head.Prompt.ID, err, out)
	}
	next := s.call(3, "tell-agent", s.win, "check the buoys", "--timeout", "5000")
	if !strings.Contains(next.Note, head.Prompt.ID) || next.Prompt.ID == head.Prompt.ID {
		t.Fatalf("missing blocker: %+v", next)
	}
	if _, err = r.WriteString("ready\n"); err != nil {
		t.Fatal(err)
	}
	s.finish("Pier checked")
	s.expect(head.Prompt.ID, "answered", 0, "check the pier", "Pier checked", true)
	waitCapture(t, s.base, s.sess, s.win, "> check the tides")
	s.finish("Tides checked")
	waitCapture(t, s.base, s.sess, s.win, "> check the buoys")
	s.finish("Buoys checked")
	s.expect(next.Prompt.ID, "answered", 0, "check the buoys", "Buoys checked", true)
	lost, err := os.ReadFile(filepath.Join(s.dir, "lost"))
	if err != nil || string(lost) != "check the pier\n" {
		t.Fatalf("unexpected input: %q %v", lost, err)
	}
}

func TestCodexProtocolStopAndQueue(t *testing.T) {
	base := t.TempDir()
	t.Setenv("PATH", base+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeScript(t, base, "codex", `here=${0%/*}
while IFS= read -r line; do
	id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\),.*/\1/p')
	case $line in
	*'"method":"initialize"'*) echo "{\"id\":$id,\"result\":{\"userAgent\":\"codex/0.99\"}}" ;;
	*'"method":"thread/start"'*) echo "{\"id\":$id,\"result\":{\"thread\":{\"id\":\"local\"}}}" ;;
	*'"method":"turn/start"'*)
		echo "$line" >> "$here/requests"
		echo "{\"id\":$id,\"result\":{\"turn\":{\"id\":\"t$id\"}}}"
		case "$line" in
		*'initial job'*) first=t$id ;;
		*) echo "{\"method\":\"turn/completed\",\"params\":{\"threadId\":\"local\",\"turn\":{\"id\":\"t$id\",\"status\":\"completed\"}}}" ;;
		esac ;;
	*'"method":"turn/interrupt"'*)
		echo "{\"id\":$id,\"result\":{}}"
		read -r release < "$here/ready"
		echo "{\"method\":\"turn/completed\",\"params\":{\"threadId\":\"local\",\"turn\":{\"id\":\"$first\",\"status\":\"interrupted\"}}}" ;;
	esac
done
`)
	path := filepath.Join(base, "ready")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	ready, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	killDaemon(t, base)
	const sess, win = "crew", "chart"
	mustCLI(t, base, "start-agent", "codex", "--protocol", "codex", "-s", sess, "--name", win, "--cwd", base)
	waitCapture(t, base, sess, win, "> type a prompt")
	s := &answerStage{t: t, base: base, sess: sess, win: win}
	s.tell("initial job")
	for _, body := range []string{"first chart", "second chart", "third chart"} {
		mustCLI(t, base, "queue", "-s", sess, "-w", win, body)
	}
	out, err := tuiosCLI(t, base, "tell-agent", "-s", sess, win, "fourth chart", "--timeout", "100")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(out, "number 4") || !strings.Contains(out, "--now") {
		t.Fatalf("missing queue position: %v %s", err, out)
	}
	stop := make(chan string, 1)
	go func() {
		out, err := tuiosCLI(t, base, "stop-turn", "-s", sess, "-w", win)
		if err != nil {
			out = err.Error() + out
		}
		stop <- strings.TrimSpace(out)
	}()
	waitCapture(t, base, sess, win, "cancelling the turn")
	select {
	case early := <-stop:
		t.Fatalf("returned before turn/completed: %s", early)
	default:
	}
	if _, err := ready.WriteString("ready\n"); err != nil {
		t.Fatal(err)
	}
	if out := <-stop; out != "The turn stopped." {
		t.Fatalf("stop: %s", out)
	}
	rows := func() string { return mustCLI(t, base, "queue", "ls", "-s", sess, "--json") }
	waitTextOf(t, "queue drains", 30*time.Second, rows, func(s string) bool { return !strings.Contains(s, "\"id\"") })
	data, err := os.ReadFile(filepath.Join(base, "requests"))
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if err != nil || len(lines) != 5 {
		t.Fatalf("want five starts: %v %s", err, data)
	}
	for i, body := range []string{"initial job", "first chart", "second chart", "third chart", "fourth chart"} {
		if !strings.Contains(lines[i], body) {
			t.Fatalf("out of order: %s", data)
		}
	}
}
