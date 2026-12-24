package tuie2e

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func rawCaller(t *testing.T, base string) func(verb string, params any) (code string) {
	t.Helper()
	conn, err := net.DialTimeout("unix", frameSocket(base), 5*time.Second)
	if err != nil {
		t.Fatalf("dial the daemon: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	br := bufio.NewReader(conn)
	return func(verb string, params any) string {
		line, _ := json.Marshal(map[string]any{"id": 1, "verb": verb, "params": params})
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
		_, werr := conn.Write(append(line, '\n'))
		raw, rerr := br.ReadBytes('\n')
		if err := errors.Join(werr, rerr); err != nil {
			return "no answer: " + err.Error()
		}
		var resp struct {
			Error *struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "not an answer: " + string(raw)
		}
		if resp.Error == nil {
			return "ok"
		}
		return resp.Error.Code
	}
}

func inBackground(call func() string) func() string {
	out := make(chan string, 1)
	go func() { out <- call() }()
	return func() string { return <-out }
}

type upgradeSender struct {
	mu       sync.Mutex
	answered []string
	refused  []string
	odd      []string
}

func (s *upgradeSender) note(list *[]string, v string) {
	s.mu.Lock()
	*list = append(*list, v)
	s.mu.Unlock()
}

func (s *upgradeSender) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.answered)
}

func answeredAtLeast(loops []*upgradeSender, n int) (bool, string) {
	var counts []int
	for _, s := range loops {
		counts = append(counts, len(s.list()))
	}
	return slices.Min(counts) >= n, fmt.Sprintf("answers of each loop: %v", counts)
}

func (s *upgradeSender) rawLoop(t *testing.T, base, verb string, params func(name string) map[string]any, prefix string, stop <-chan struct{}) {
	var conn net.Conn
	var br *bufio.Reader
	defer func() {
		if conn != nil {
			_ = conn.Close()
		}
	}()
	for i := 0; ; i++ {
		select {
		case <-stop:
			return
		case <-time.After(20 * time.Millisecond):
		}
		if conn == nil {
			c, err := net.DialTimeout("unix", frameSocket(base), 5*time.Second)
			if err != nil {
				t.Errorf("%s: dial: %v", verb, err)
				return
			}
			conn, br = c, bufio.NewReader(c)
		}
		name := fmt.Sprintf("%s-%04d", prefix, i)
		line, _ := json.Marshal(map[string]any{"id": i, "verb": verb, "params": params(name)})
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
		_, werr := conn.Write(append(line, '\n'))
		raw, rerr := br.ReadBytes('\n')
		var resp struct {
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		switch err := errors.Join(werr, rerr); {
		case err != nil:
			s.note(&s.odd, name+": "+err.Error())
			_ = conn.Close()
			conn = nil
		case json.Unmarshal(raw, &resp) != nil:
			s.note(&s.odd, name+": "+string(raw))
		case resp.Error == nil:
			s.note(&s.answered, name)
		case resp.Error.Code == session.ErrVerbUpgradeTryAgain:
			s.note(&s.refused, name)
			_ = conn.Close()
			conn = nil
		default:
			s.note(&s.odd, name+": "+resp.Error.Code+": "+resp.Error.Message)
			if resp.Error.Code == session.ErrVerbDaemonUpgrading {
				_ = conn.Close()
				conn = nil
			}
		}
	}
}

func missingFrom(want []string, have string) []string {
	var out []string
	for _, w := range want {
		if !strings.Contains(have, w) {
			out = append(out, w)
		}
	}
	return out
}

// TestDaemonUpgradeKeepsWhatItAnswered sends mail, takes holds, adds tasks and
// pushes states in loops on open connections while the daemon is upgraded.
// Every request the old image answered ok must be in the new image, and every
// one it refused as not run must be absent. A VerbClient that sends mail
// through the same upgrade must see no error, and each of its messages must
// arrive once.
func TestDaemonUpgradeKeepsWhatItAnswered(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	second := copyTuios(t)
	const sess = "e2e-answered"
	mailTo := newCommandWindow(t, base, sess, "mail", false, "sh", "-c", "exec sleep 600")
	resendTo := newCommandWindow(t, base, sess, "resend", false, "sh", "-c", "exec sleep 600")
	senders := make([]string, 16)
	for i := range senders {
		senders[i] = newCommandWindow(t, base, sess, fmt.Sprintf("sender%d", i), false, "sh", "-c", "exec sleep 600")
	}
	img := helloImage(t, base)

	t.Setenv("XDG_RUNTIME_DIR", xdgDir(base, "XDG_RUNTIME_DIR"))
	if sock, err := session.GetSocketPath(); err != nil || sock != frameSocket(base) {
		t.Fatalf("the client would dial %s and not the daemon of this test: %v", sock, err)
	}
	tui := session.NewTUIClient()
	if err := tui.Connect("e2e", 80, 24); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tui.Close() }()
	state, err := tui.AttachSession(sess, false, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	tui.StartReadLoop()
	pushed := slices.IndexFunc(state.Windows, func(w session.WindowState) bool { return w.ID == mailTo })
	if pushed < 0 {
		t.Fatalf("the attached state has no window %s", mailTo)
	}

	client, err := session.DialVerbClientAt(frameSocket(base), "e2e")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	var mail, holds, tasks, resent, pushes upgradeSender
	var longest time.Duration
	wg.Go(func() {
		next := 0
		mail.rawLoop(t, base, "send-agent-message", func(n string) map[string]any {
			next++
			return map[string]any{"session": sess, "to": mailTo, "from": senders[next%8], "text": n}
		}, "mail", stop)
	})
	wg.Go(func() {
		holds.rawLoop(t, base, "take-hold", func(n string) map[string]any {
			return map[string]any{"name": n, "reason": "test", "ttl": 600000}
		}, "hold", stop)
	})
	wg.Go(func() {
		tasks.rawLoop(t, base, "add-task", func(n string) map[string]any {
			return map[string]any{"session": sess, "title": n}
		}, "task", stop)
	})
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
			name := fmt.Sprintf("resent-%04d", i)
			started := time.Now()
			_, err := client.Call("send-agent-message", map[string]any{"session": sess, "to": resendTo, "from": senders[8+i%8], "text": name})
			longest = max(longest, time.Since(started))
			if err != nil {
				resent.note(&resent.odd, name+": "+err.Error())
				return
			}
			resent.note(&resent.answered, name)
		}
	})
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
			name := fmt.Sprintf("push-%04d", i)
			state.Windows[pushed].CustomName = name
			if err := tui.UpdateState(state); err != nil {
				return
			}
			if _, err := tui.RefreshSessionList(); err != nil {
				return
			}
			pushes.note(&pushes.answered, name)
		}
	})

	senderLoops := []*upgradeSender{&mail, &holds, &tasks, &resent, &pushes}
	waitUntil(t, "every loop has 15 answers before the upgrade", 20*time.Second, func() (bool, string) {
		return answeredAtLeast(senderLoops, 15)
	})
	_ = mustCall(t, base, "test-handoff", map[string]any{"binary": second, "hold_ms": 300})
	after := awaitNewImage(t, base, img, 30*time.Second)
	atSwitch := len(mail.list())
	waitUntil(t, "the mail loop has 10 answers of the new image", 20*time.Second, func() (bool, string) {
		n := len(mail.list())
		return n >= atSwitch+10, fmt.Sprintf("%d answers, %d at the switch", n, atSwitch)
	})
	close(stop)
	wg.Wait()

	text := func(verb string, params map[string]any) string {
		raw, err := json.Marshal(mustCall(t, base, verb, params))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	read := func(to string) string {
		return text("read-agent-messages", map[string]any{"session": sess, "to": to, "peek": true, "limit": 1000})
	}
	gotMail, gotResent := read(mailTo), read(resendTo)
	gotHolds := text("list-holds", map[string]any{})
	gotTasks := text("list-tasks", map[string]any{"session": sess})
	windows := text("list-windows", map[string]any{"session": sess})
	stats := handoffStats(t, base)

	report := map[string]any{"instance_before": img.Instance, "instance_after": after.Instance, "stats": stats}
	for _, c := range []struct {
		what string
		s    *upgradeSender
		have string
	}{{"mail", &mail, gotMail}, {"holds", &holds, gotHolds}, {"tasks", &tasks, gotTasks}, {"resent mail", &resent, gotResent}} {
		lost := missingFrom(c.s.answered, c.have)
		kept := len(c.s.refused) - len(missingFrom(c.s.refused, c.have))
		report[c.what] = map[string]any{"answered": len(c.s.answered), "refused": c.s.refused, "odd": c.s.odd, "lost": lost}
		if len(c.s.answered) < 20 {
			t.Errorf("%s: only %d calls were answered, the test proves nothing: %v", c.what, len(c.s.answered), c.s.odd)
		}
		if len(lost) > 0 {
			t.Errorf("ASSERTION: %s: %d of %d calls answered ok are not in the new daemon: %v", c.what, len(lost), len(c.s.answered), lost)
		}
		if kept > 0 {
			t.Errorf("ASSERTION: %s: %d calls refused as not run are in the new daemon: %v", c.what, kept, c.s.refused)
		}
		if len(c.s.odd) > 0 {
			t.Errorf("ASSERTION: %s: calls ended with neither an answer nor a refusal to try again: %v", c.what, c.s.odd)
		}
	}
	for _, m := range resent.answered {
		if n := strings.Count(gotResent, "\""+m+"\""); n > 1 {
			t.Errorf("ASSERTION: %s arrived %d times", m, n)
		}
	}
	if len(mail.refused)+len(holds.refused)+len(tasks.refused) == 0 {
		t.Error("no call was refused during the upgrade, the test proves nothing about calls that wait")
	}
	report["pushes"] = pushes.answered
	if len(pushes.answered) < 5 {
		t.Errorf("only %d state pushes were answered", len(pushes.answered))
	} else if last := pushes.answered[len(pushes.answered)-1]; !slices.ContainsFunc([]string{last, nextPush(last)}, func(n string) bool { return strings.Contains(windows, n) }) {
		t.Errorf("ASSERTION: the last state push answered was %s, and the new daemon has: %s", last, windows)
	}
	t.Logf("paused %v ms, longest wait of a call %s, refused %d mail %d holds %d tasks", stats["paused_ms"], longest.Round(time.Millisecond), len(mail.refused), len(holds.refused), len(tasks.refused))
	writeHandoffArtifact(t, report)
}

func nextPush(name string) string {
	var n int
	_, _ = fmt.Sscanf(name, "push-%d", &n)
	return fmt.Sprintf("push-%04d", n+1)
}

// TestDaemonUpgradePutBackServesHeldRequests removes the new binary after the
// handoff stopped the requests, so the upgrade is put back. A call that came
// on an open connection meanwhile must be answered ok by the same daemon, on
// the same connection, and its message must be there.
func TestDaemonUpgradePutBackServesHeldRequests(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	second := copyTuios(t)
	const sess = "e2e-putback"
	win := newCommandWindow(t, base, sess, "anchor", false, "sh", "-c", "exec sleep 600")
	img := helloImage(t, base)
	conn, err := net.DialTimeout("unix", frameSocket(base), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	br := bufio.NewReader(conn)
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	send := func(text string) string {
		_, _ = fmt.Fprintf(conn, `{"id":1,"verb":"send-agent-message","params":{"session":%q,"to":%q,"text":%q}}`+"\n", sess, win, text)
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("ASSERTION: the call %q got no answer: %v", text, err)
		}
		return line
	}
	if got := send("before"); !strings.Contains(got, "message_id") {
		t.Fatalf("the call before the upgrade got %s", got)
	}
	_ = mustCall(t, base, "test-handoff", map[string]any{"binary": second, "hold_ms": 700})
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	got := send("held")
	took := time.Since(started)
	if !strings.Contains(got, "message_id") {
		t.Errorf("ASSERTION: the call that waited through a put-back upgrade got %s", got)
	}
	if took < 200*time.Millisecond {
		t.Errorf("the call was answered after %s, so it did not wait", took)
	}
	if after := helloImage(t, base); after.Instance != img.Instance {
		t.Errorf("the daemon changed from %s to %s, so the upgrade was not put back", img.Instance, after.Instance)
	}
	raw, _ := json.Marshal(mustCall(t, base, "read-agent-messages", map[string]any{"session": sess, "to": win, "peek": true}))
	if !strings.Contains(string(raw), "held") {
		t.Errorf("ASSERTION: the message answered ok is not there: %s", raw)
	}
}
