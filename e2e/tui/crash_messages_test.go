package tuie2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func crashRounds(t *testing.T, usual int) int {
	t.Helper()
	v := os.Getenv("TUIOS_E2E_CRASH_ROUNDS")
	if v == "" {
		return usual
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func messageLogOf(base string) string {
	return filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "sessions", "messages", "messages.log")
}

func killNine(t *testing.T, base string, pid int) {
	t.Helper()
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatalf("kill -9 the daemon: %v", err)
	}
	waitUntil(t, "the daemon is dead", uiTimeout, func() (bool, string) {
		return syscall.Kill(pid, 0) != nil, "the daemon lives"
	})
}

func crashDaemon(t *testing.T, base string, env ...string) {
	t.Helper()
	killNine(t, base, helloImage(t, base).PID)
	startHandoffDaemon(t, base, env...)
}

type crashSet struct {
	t               *testing.T
	base, sess, win string
	unread          []string
	queued          []string
	holds           []string
	tasks           []string
	sessions        map[string]string
}

func rowsOf(res map[string]any, list, field string) []string {
	out := []string{}
	rows, _ := res[list].([]any)
	for _, r := range rows {
		row, _ := r.(map[string]any)
		out = append(out, fmt.Sprint(row[field]))
	}
	return out
}

func (c *crashSet) same(what string, got, want []string) {
	c.t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		c.t.Fatalf("ASSERTION: after the crash the %s are %v, and the daemon answered ok for %v", what, got, want)
	}
}

func (c *crashSet) check() {
	c.t.Helper()
	res := mustCall(c.t, c.base, "read-agent-messages", map[string]any{"session": c.sess, "unread": true, "peek": true, "limit": 256})
	c.same("unread messages", rowsOf(res, "messages", "text"), c.unread)
	res = mustCall(c.t, c.base, "list-queued", map[string]any{"session": c.sess, "window": c.win})
	c.same("queued prompts", rowsOf(res, "entries", "preview"), c.queued)
	c.same("holds", rowsOf(mustCall(c.t, c.base, "list-holds", map[string]any{}), "holds", "name"), c.holds)
	c.same("task cards", rowsOf(mustCall(c.t, c.base, "list-tasks", map[string]any{"session": c.sess}), "tasks", "title"), c.tasks)
	for name, text := range c.sessions {
		res = mustCall(c.t, c.base, "read-agent-messages", map[string]any{"session": name, "unread": true, "peek": true})
		c.same("messages of the new session "+name, rowsOf(res, "messages", "text"), []string{text})
	}
}

// TestWhatTheDaemonAnsweredIsThereAfterAKill kills the daemon with SIGKILL
// right after it answered ok, 50 times, each time after another kind of
// change. What each command reported must be there one time after the next
// start: mail, read marks, queued prompts, holds, task cards, and the first
// mail of a session that is newer than the last save of its state.
func TestWhatTheDaemonAnsweredIsThereAfterAKill(t *testing.T) {
	requireReal(t, "kills a daemon process")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	s := newStallStageAt(t, base, "crash-kept")
	s.hook("UserPromptSubmit", "working")
	c := &crashSet{t: t, base: base, sess: s.sess, win: s.win, sessions: map[string]string{}}
	call := func(verb string, params map[string]any) map[string]any {
		t.Helper()
		res := mustCall(t, base, verb, params)
		if res["saved"] == false {
			t.Fatalf("%s says that nothing is saved: %v", verb, res)
		}
		return res
	}
	agent := func() {
		t.Helper()
		mustCall(t, base, "set-agent-state", map[string]any{"session": c.sess, "window": c.win, "state": "working", "harness": "claude-code"})
	}
	queue := func(name string) map[string]any {
		t.Helper()
		agent()
		return call("queue-prompt", map[string]any{"session": c.sess, "window": c.win, "text": name, "client_id": name})
	}
	steps := []func(name string){
		func(name string) {
			call("send-agent-message", map[string]any{"session": c.sess, "to": c.win, "text": name})
			c.unread = append(c.unread, name)
		},
		func(name string) {
			if len(c.queued) > 6 {
				agent()
				call("cancel-queued", map[string]any{"session": c.sess, "window": c.win, "all": true})
				c.queued = nil
				return
			}
			queue(name)
			c.queued = append(c.queued, name)
		},
		func(name string) {
			call("send-agent-message", map[string]any{"session": c.sess, "to": "human", "text": name})
			c.unread = append(c.unread, name)
		},
		func(name string) {
			call("take-hold", map[string]any{"name": name, "reason": "crash", "ttl": 3600000})
			c.holds = append(c.holds, name)
		},
		func(string) {
			if len(c.queued) == 0 {
				return
			}
			again := c.queued[len(c.queued)-1]
			if res := queue(again); res["duplicate"] != true {
				t.Fatalf("ASSERTION: the daemon queued %s again after a crash: %v", again, res)
			}
		},
		func(string) {
			res := call("read-agent-messages", map[string]any{"session": c.sess, "to": c.win, "unread": true, "limit": 1})
			for _, text := range rowsOf(res, "messages", "text") {
				c.unread = slices.DeleteFunc(c.unread, func(s string) bool { return s == text })
			}
		},
		func(name string) {
			call("add-task", map[string]any{"session": c.sess, "title": name})
			c.tasks = append(c.tasks, name)
		},
		func(string) {
			if len(c.holds) > 1 {
				call("release-hold", map[string]any{"name": c.holds[0]})
				c.holds = c.holds[1:]
			}
		},
		func(name string) {
			if len(c.sessions) > 3 {
				return
			}
			if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
				t.Fatalf("create session: %v\n%s", err, out)
			}
			call("send-agent-message", map[string]any{"session": name, "to": "human", "text": "first " + name})
			c.sessions[name] = "first " + name
		},
	}
	rounds := crashRounds(t, 50)
	for i := range rounds {
		steps[i%len(steps)](fmt.Sprintf("round-%02d-%x", i, i*7919))
		crashDaemon(t, base)
		c.check()
	}
	info, err := os.Stat(messageLogOf(base))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("ASSERTION: the message log is %v, %v, want mode 0600", info, err)
	}
	t.Logf("%d kills. Kept: %d mails, %d prompts, %d holds, %d cards, %d new sessions", rounds, len(c.unread), len(c.queued), len(c.holds), len(c.tasks), len(c.sessions))
}

// TestMailKeepsItsStashedFile sends mail with a file from the stash, then ends
// the daemon with SIGKILL and later with kill-server. The file is there for as
// long as the mail is, and a file that no mail names is gone.
func TestMailKeepsItsStashedFile(t *testing.T) {
	requireReal(t, "kills a daemon process")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "files", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	stash := func(name string) string {
		t.Helper()
		src := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(src, []byte("the whole "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(mustCall(t, base, "stash-put", map[string]any{"session": "files", "path": src})["path"])
	}
	named, loose := stash("answer.txt"), stash("loose.txt")
	mustCall(t, base, "send-agent-message", map[string]any{"session": "files", "to": "human", "text": "see the file", "attachments": []string{named}})
	check := func(after string) {
		t.Helper()
		listed := rowsOf(mustCall(t, base, "stash-list", map[string]any{"session": "files"}), "entries", "path")
		if data, err := os.ReadFile(named); err != nil || string(data) != "the whole answer.txt" {
			t.Errorf("ASSERTION: after %s the file of the mail is %q, %v", after, data, err)
		}
		if _, err := os.Stat(loose); err == nil {
			t.Errorf("ASSERTION: after %s the file that no mail names is still there", after)
		}
		if !slices.Equal(listed, []string{named}) {
			t.Errorf("ASSERTION: after %s the stash lists %v, want %s", after, listed, named)
		}
	}
	crashDaemon(t, base)
	check("a kill")
	killDaemonNow(t, base)
	startHandoffDaemon(t, base)
	check("kill-server")
}

func (s *stallStage) again() {
	s.t.Helper()
	script := filepath.Join(filepath.Dir(s.mode), "box.sh")
	s.cli("start the stand-in again", "send-text", "-s", s.sess, "-w", s.win, "clear; bash "+script+" "+s.mode+"\n")
	s.waitScreen("the stand-in drew its box again", func(text string) bool { return strings.Contains(text, "fakeclaude ready") })
	s.hook("SessionStart", "idle")
	s.hook("UserPromptSubmit", "working")
}

func (s *stallStage) maybeTyped(text string) string {
	s.t.Helper()
	var res struct {
		Items []struct {
			Kind      string   `json:"kind"`
			Window    string   `json:"window"`
			Summary   string   `json:"summary"`
			RequestID string   `json:"request_id"`
			Options   []string `json:"options"`
		} `json:"items"`
	}
	out := s.cli("list-attention", "list-attention", "--json")
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		s.t.Fatalf("list-attention: %v\n%s", err, out)
	}
	for _, it := range res.Items {
		if it.Kind == "ask" && it.Window == s.win && strings.Contains(strings.ToLower(it.Summary), "maybe typed") && strings.Contains(it.Summary, text) {
			return it.RequestID
		}
	}
	return ""
}

// TestAPromptIsNeverTypedTwiceAfterAKill kills the daemon with SIGKILL at a
// different moment around the typing of a queued prompt in each round. After
// the start the prompt is taken, or still waits, or the Inbox says "maybe
// typed". It is never lost, and tuios never types it a second time unless the
// person answers "Type it again". The last kill comes while the prompt is on the
// screen and the agent did not take it yet.
func TestAPromptIsNeverTypedTwiceAfterAKill(t *testing.T) {
	requireReal(t, "kills a daemon process")
	base := t.TempDir()
	writeConfig(t, base, "[daemon]\nrespond_from_shell = true\n")
	startHandoffDaemon(t, base)
	s := newStallStageAt(t, base, "crash-typing")
	s.hook("UserPromptSubmit", "working")
	rounds := crashRounds(t, 12)
	seen := map[string]int{}
	for i := range rounds {
		name := fmt.Sprintf("typed-%02d-%x", i, i*7919+4096)
		s.cli("queue "+name, "queue", "-s", s.sess, "-w", s.win, name)
		pid := helloImage(t, base).PID
		s.rest()
		pause(t, "the kill lands at another moment of the typing in each round", time.Duration(700+i*600/rounds)*time.Millisecond)
		killNine(t, base, pid)
		startHandoffDaemon(t, base)
		taken := s.takenCount(name)
		state := "gone"
		for _, row := range s.queuedRows() {
			if row["preview"] == name {
				state = fmt.Sprint(row["state"])
			}
		}
		seen[fmt.Sprintf("%s, taken %d", state, taken)]++
		if state == "gone" && taken != 1 || state == "waiting" && taken != 0 || taken > 1 {
			t.Fatalf("ASSERTION: round %d: after the kill %s is %q in the queue, and the agent took it %d times", i, name, state, taken)
		}
		s.again()
		s.rest()
		switch state {
		case "waiting":
			s.waitTaken(name, "the agent takes "+name+" after the crash")
		case "asks":
			id := s.maybeTyped(name)
			if id == "" {
				t.Fatalf("ASSERTION: the Inbox does not say that %s is maybe typed\n%s", name, s.cli("list-attention", "list-attention"))
			}
			pause(t, "nothing on screen says that tuios does not type the prompt", 2*time.Second)
			if n := s.takenCount(name); n != taken {
				t.Fatalf("ASSERTION: tuios typed %s again by itself: %d times", name, n)
			}
			answer := "Drop it"
			if taken == 0 {
				answer = "Type it again"
			}
			mustCall(t, base, "answer-ask", map[string]any{"request_id": id, "answer": answer})
			if taken == 0 {
				s.waitTaken(name, "the agent takes "+name+" after the answer")
			}
		}
		s.hook("UserPromptSubmit", "working")
		waitUntil(t, "the queue is empty", uiTimeout, func() (bool, string) {
			return len(s.queuedRows()) == 0, s.queueState()
		})
		if n := s.takenCount(name); n != 1 {
			t.Fatalf("ASSERTION: the agent took %s %d times, want once", name, n)
		}
	}
	t.Logf("%d kills: %v", rounds, seen)

	const left = "left-in-the-box-5e1d"
	s.rest()
	s.setMode("busy")
	s.queue(left)
	crashDaemon(t, base)
	if out := s.queueState(); !strings.Contains(out, "  asks  ") {
		t.Fatalf("ASSERTION: the prompt was on the screen at the kill, and after it the queue is:\n%s", out)
	}
	if s.maybeTyped(left) == "" {
		t.Errorf("ASSERTION: the Inbox does not say that the prompt is maybe typed\n%s", s.cli("list-attention", "list-attention"))
	}
}

// TestAnOlderTuiosInBetweenTypesNothingTwice rolls back to a tuios that does not
// know the message log and then comes forward again. In the first case the
// older one is started on the files that the newer one left. In the second a
// live upgrade gives it the queue, and it types the prompt. Then the newer one
// starts on the old log. It types nothing by itself, and the Inbox says "maybe
// typed". With no TUIOS_E2E_OLD_BIN the first case takes the stamp out of the
// saved session, as an older tuios does when it saves, and the second is
// skipped.
func TestAnOlderTuiosInBetweenTypesNothingTwice(t *testing.T) {
	requireReal(t, "kills a daemon process")
	oldBin := os.Getenv("TUIOS_E2E_OLD_BIN")
	stage := func(t *testing.T, name string) *stallStage {
		t.Helper()
		base := t.TempDir()
		writeConfig(t, base, "[daemon]\nrespond_from_shell = true\n")
		startHandoffDaemon(t, base)
		s := newStallStageAt(t, base, name)
		s.hook("UserPromptSubmit", "working")
		return s
	}
	saved := func(s *stallStage) string {
		return filepath.Join(xdgDir(s.base, "XDG_STATE_HOME"), "tuios", "sessions", s.sess+".json")
	}
	const stamp = `"message_log": true`
	asks := func(s *stallStage, prompt string, taken int) string {
		s.t.Helper()
		if out := s.queueState(); !strings.Contains(out, "  asks  ") {
			s.t.Fatalf("ASSERTION: after the older tuios the queue is:\n%s", out)
		}
		id := s.maybeTyped(prompt)
		if id == "" {
			s.t.Fatalf("ASSERTION: the Inbox does not say that the prompt is maybe typed\n%s", s.cli("list-attention", "list-attention"))
		}
		s.again()
		s.rest()
		pause(s.t, "nothing on screen says that tuios does not type the prompt", 3*time.Second)
		if n := s.takenCount(prompt); n != taken {
			s.t.Fatalf("ASSERTION: the agent took %s %d times, want %d", prompt, n, taken)
		}
		return id
	}

	t.Run("restart", func(t *testing.T) {
		s := stage(t, "crash-older-restart")
		const prompt = "before-the-roll-back"
		s.cli("queue", "queue", "-s", s.sess, "-w", s.win, prompt)
		s.cli("hold", "hold", "take", "old-hold", "--reason", "roll back", "--ttl", "1h")
		waitUntil(t, "the session is saved with its stamp", uiTimeout, func() (bool, string) {
			data, _ := os.ReadFile(saved(s))
			return strings.Contains(string(data), stamp), string(data)
		})
		killNine(t, s.base, helloImage(t, s.base).PID)
		if oldBin == "" {
			data, err := os.ReadFile(saved(s))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(saved(s), bytes.Replace(data, []byte(stamp), []byte(`"message_log": false`), 1), 0o600); err != nil {
				t.Fatal(err)
			}
		} else {
			if out, err := tuiosCLIBinEnv(t, oldBin, s.base, nil, "start-server"); err != nil {
				t.Fatalf("start the older tuios: %v\n%s", err, out)
			}
			waitUntil(t, "the older tuios saves the session", uiTimeout, func() (bool, string) {
				data, _ := os.ReadFile(saved(s))
				return len(data) > 0 && !strings.Contains(string(data), stamp), string(data)
			})
			killNine(t, s.base, helloImage(t, s.base).PID)
		}
		startHandoffDaemon(t, s.base)
		id := asks(s, prompt, 0)
		if rows := rowsOf(mustCall(t, s.base, "list-holds", map[string]any{}), "holds", "name"); len(rows) != 0 {
			t.Errorf("ASSERTION: a hold that the older tuios dropped is back: %v", rows)
		}
		mustCall(t, s.base, "answer-ask", map[string]any{"request_id": id, "answer": "Type it again"})
		s.waitTaken(prompt, "the agent takes the prompt after the answer")
	})

	t.Run("live upgrade", func(t *testing.T) {
		if oldBin == "" {
			t.Skip("set TUIOS_E2E_OLD_BIN to a tuios from before the message log")
		}
		s := stage(t, "crash-older-upgrade")
		const prompt = "typed-by-the-older-one"
		s.cli("queue", "queue", "-s", s.sess, "-w", s.win, prompt)
		s.upgrade(oldBin)
		s.rest()
		s.waitTaken(prompt, "the older tuios types the prompt")
		killNine(t, s.base, helloImage(t, s.base).PID)
		startHandoffDaemon(t, s.base)
		asks(s, prompt, 1)
	})
}

// TestADamagedMessageLogTypesNothingByItself cuts the log in its last line,
// then breaks a line in the middle. A cut line is a write that never ended, so
// the rest comes back as it was. After the damage the rest comes back too, but
// tuios asks one time for all prompts of the pane, and types none by itself.
func TestADamagedMessageLogTypesNothingByItself(t *testing.T) {
	requireReal(t, "kills a daemon process")
	base := t.TempDir()
	writeConfig(t, base, "[daemon]\nrespond_from_shell = true\n")
	startHandoffDaemon(t, base)
	s := newStallStageAt(t, base, "crash-damaged")
	s.hook("UserPromptSubmit", "working")
	log := messageLogOf(base)
	for _, name := range []string{"whole-one", "whole-two"} {
		s.cli("queue "+name, "queue", "-s", s.sess, "-w", s.win, name)
	}
	s.cli("mail", "send-agent-message", "-s", s.sess, "-w", "human", "mail-before")
	s.cli("mail", "send-agent-message", "-s", s.sess, "-w", "human", "mail-that-is-cut")
	killNine(t, base, helloImage(t, base).PID)
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, data[:len(data)-20], 0o600); err != nil {
		t.Fatal(err)
	}
	startHandoffDaemon(t, base)
	mail := s.cli("read mail", "read-agent-messages", "-s", s.sess, "-w", "human", "--peek")
	if !strings.Contains(mail, "mail-before") || strings.Contains(mail, "mail-that-is-cut") {
		t.Errorf("ASSERTION: a log with a cut last line gives:\n%s", mail)
	}
	if out := s.queueState(); strings.Count(out, "waiting") != 2 {
		t.Fatalf("ASSERTION: a cut last line changed the queue:\n%s", out)
	}

	killNine(t, base, helloImage(t, base).PID)
	if data, err = os.ReadFile(log); err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(data, []byte("mail-before"))
	if at < 0 {
		t.Fatalf("the log does not hold the mail:\n%s", data)
	}
	data[at] ^= 0x20
	if err := os.WriteFile(log, data, 0o600); err != nil {
		t.Fatal(err)
	}
	startHandoffDaemon(t, base)
	if out := s.queueState(); strings.Count(out, "  asks  ") != 2 {
		t.Fatalf("ASSERTION: after the damage the queue is:\n%s", out)
	}
	inbox := s.cli("list-attention", "list-attention")
	if !strings.Contains(inbox, "was damaged") {
		t.Errorf("ASSERTION: the Inbox does not say that the file was damaged:\n%s", inbox)
	}
	id := s.maybeTyped("2 messages")
	if id == "" {
		t.Fatalf("ASSERTION: the Inbox does not ask one time for both prompts:\n%s", inbox)
	}
	s.again()
	s.rest()
	pause(t, "nothing on screen says that tuios does not type the prompts", 3*time.Second)
	if n := s.takenCount("whole-"); n != 0 {
		t.Fatalf("ASSERTION: tuios typed %d prompts by itself after the damage", n)
	}
	mustCall(t, base, "answer-ask", map[string]any{"request_id": id, "answer": "Type them again"})
	s.waitTaken("whole-one", "the agent takes the first prompt")
	s.hook("UserPromptSubmit", "working")
	s.rest()
	s.waitTaken("whole-two", "the agent takes the second prompt")
	saved, _ := filepath.Glob(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "sessions", "archive", "messages.log.*.bak"))
	if len(saved) != 1 {
		t.Errorf("ASSERTION: the damaged log is not kept: %v", saved)
	}
}

// TestASlowDiskDoesNotHoldACommandAndLosesNothing gives the daemon a disk that
// needs 3 seconds for each fsync. Every command answers at once, a SIGKILL
// right after loses nothing, and a prompt is typed only after its mark is on
// the disk.
func TestASlowDiskDoesNotHoldACommandAndLosesNothing(t *testing.T) {
	requireReal(t, "kills a daemon process")
	base := t.TempDir()
	slow := knob("fsync_ms=3000")
	startHandoffDaemon(t, base, slow)
	s := newStallStageAt(t, base, "crash-slow-disk")
	s.hook("UserPromptSubmit", "working")
	c := &crashSet{t: t, base: base, sess: s.sess, win: s.win}
	pid := helloImage(t, base).PID
	for i, call := range []struct {
		verb   string
		params map[string]any
	}{
		{"send-agent-message", map[string]any{"session": s.sess, "to": s.win, "text": "slow-mail"}},
		{"queue-prompt", map[string]any{"session": s.sess, "window": s.win, "text": "slow-prompt"}},
		{"take-hold", map[string]any{"name": "slow-hold", "reason": "crash", "ttl": 3600000}},
		{"add-task", map[string]any{"session": s.sess, "title": "slow-card"}},
	} {
		began := time.Now()
		res := mustCall(t, base, call.verb, call.params)
		if took := time.Since(began); took > 1500*time.Millisecond || res["saved"] == false {
			t.Errorf("ASSERTION: call %d, %s, took %s on a slow disk: %v", i, call.verb, took, res)
		}
	}
	killNine(t, base, pid)
	startHandoffDaemon(t, base, slow)
	c.unread, c.queued, c.holds, c.tasks = []string{"slow-mail"}, []string{"slow-prompt"}, []string{"slow-hold"}, []string{"slow-card"}
	c.check()
	s.again()
	began := time.Now()
	s.rest()
	waitUntil(t, "the agent takes the prompt", 3*uiTimeout, func() (bool, string) {
		return s.takenCount("slow-prompt") > 0, s.queueState()
	})
	if took := time.Since(began); took < 3*time.Second {
		t.Errorf("ASSERTION: the prompt was typed after %s, before its mark was on the disk", took)
	}
}

// TestAFolderThatCannotBeWrittenIsSaid starts the daemon with a folder that it
// cannot write. A command says that the save is not sure. Once the folder can
// be written, tuios saves what it has with no new command.
func TestAFolderThatCannotBeWrittenIsSaid(t *testing.T) {
	requireReal(t, "kills a daemon process")
	if os.Geteuid() == 0 {
		t.Skip("root can write each folder")
	}
	base := t.TempDir()
	dir := filepath.Dir(messageLogOf(base))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	startHandoffDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "full", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	res := mustCall(t, base, "send-agent-message", map[string]any{"session": "full", "to": "human", "text": "not-sure"})
	if res["saved"] != false || res["warning"] == nil {
		t.Errorf("ASSERTION: the answer does not say that the save is not sure: %v", res)
	}
	out, err := tuiosCLI(t, base, "send-agent-message", "-s", "full", "-w", "human", "not-sure-either")
	if err != nil || !strings.Contains(out, "cannot confirm the save") {
		t.Errorf("ASSERTION: the command does not say it: %v\n%s", err, out)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "tuios saves the mail by itself", 3*uiTimeout, func() (bool, string) {
		data, _ := os.ReadFile(messageLogOf(base))
		return bytes.Contains(data, []byte("not-sure-either")), string(data)
	})
	crashDaemon(t, base)
	c := &crashSet{t: t, base: base, sess: "full"}
	got := rowsOf(mustCall(t, base, "read-agent-messages", map[string]any{"session": "full", "unread": true, "peek": true}), "messages", "text")
	c.same("messages", got, []string{"not-sure", "not-sure-either"})
}
