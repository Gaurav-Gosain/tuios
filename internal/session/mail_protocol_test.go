package session

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMailChecksTheProtocolLine(t *testing.T) {
	p := newMailPane(t, "codex", "codex", "printf '\\033[?2004h'\n"+proofReadLine)
	p.d.markProtocolPane(p.window, "codex")
	defer p.d.unmarkProtocolPane(p.window)
	for _, tc := range []struct {
		line  string
		state string
	}{
		{"> pending draft", "The input box contains text."},
		{"> type a prompt", "The input box contains text."},
		{"answer> press a number", "The pane shows a question."},
		{"> \x1b[2mworking, Ctrl+C cancels\x1b[0m", "tuios cannot see the full input box."},
		{"> \x1b[2mstarting\x1b[0m", "tuios cannot see the full input box."},
		{"the prompt is gone", "tuios cannot see the full input box."},
		{"> \x1b[2mtype a prompt\x1b[0m", "The input box is empty."},
	} {
		paintPane(t, p.pty, tc.line)
		if got := p.d.promptBoxState(p.sess, mailProof{pty: p.pty, harness: "codex"}); got != tc.state {
			t.Errorf("line %q: %q", tc.line, got)
		}
		if why, _ := p.d.mailProof(p.sess, p.window); why == "" {
			t.Errorf("mail goes to another program at %q", tc.line)
		}
	}
}

func TestProtocolDraftAfterSwallowedEnter(t *testing.T) {
	for _, step := range []string{"hold", "paste", "changed", "enter", "tab", "clipped", "mail", "mail changed"} {
		t.Run(step, func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			d.promptStallOverride = 200 * time.Millisecond
			d.mailWake.grace, d.queue.rest, d.queue.quiet = 20*time.Millisecond, 20*time.Millisecond, 20*time.Millisecond
			d.SetMailWake(true)
			s, lead, window := twoWindowSession(t, d, "proof")
			d.markProtocolPane(window, "codex")
			defer d.unmarkProtocolPane(window)
			dir := t.TempDir()
			p := &mailPane{d: d, sess: s, lead: lead, window: window, got: filepath.Join(dir, "got"), pty: s.GetPTY(ptyIDOfWindow(t, s, window))}
			text, draw := "next", "> next"
			switch step {
			case "paste":
				draw = "answer> press a number"
			case "changed", "mail changed":
				draw = "> another draft"
			case "tab":
				text, draw = "a\tb", "> a\tb"
			case "clipped":
				text = strings.Repeat("abc", 300) + "\nsecond"
				if err := p.pty.Resize(20, 24); err != nil {
					t.Fatal(err)
				}
				draw = "> cabcabcabc↵second"
			case "mail":
				draw = "> ${body%?????}"
				if err := p.pty.Resize(180, 24); err != nil {
					t.Fatal(err)
				}
			}
			script := "stty raw -echo\nprintf '\\033[?2004h\\033[2J\\033[H> \\033[2mtype a prompt\\033[0m'\n" +
				"IFS= read -r -d '~' start; IFS= read -r -d '~' body\nprintf '%s~%s~' \"$start\" \"$body\" > got\n" +
				"printf '\\033[2J\\033[H%s' \"" + draw + "\"\ncat >> got; :\n"
			if err := os.WriteFile(filepath.Join(dir, "agent-proto"), []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			runInPane(t, d, s, window, "cd "+dir+" && exec /bin/bash agent-proto")
			eventually(t, "the protocol pane draws its prompt", 3*time.Second, func() bool {
				return p.pty.BracketedPasteOn() && strings.Contains(p.pty.CaptureContent(false, false), "type a prompt")
			})
			if _, ok, err := s.ApplyAgentReport(window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "codex"}); err != nil || !ok {
				t.Fatalf("idle report: %v %v", ok, err)
			}
			if why, _ := d.mailProof(s, window); why != "" {
				t.Fatalf("the empty prompt is held: %s", why)
			}
			if strings.HasPrefix(step, "mail") {
				p.mail("private text")
				eventually(t, "the notice stalled", 3*time.Second, func() bool {
					d.queue.mu.Lock()
					defer d.queue.mu.Unlock()
					pq := d.queue.panes[window]
					return pq != nil && len(pq.entries) > 0 && pq.entries[0].state == queueStalled
				})
				p.waiting(t)
				enters := 1
				if step == "mail changed" {
					enters = 0
				}
				if got := p.received(); !strings.Contains(got, "1 unread tuios message") || strings.Contains(got, "private text") || strings.Count(got, "\r") != enters {
					t.Fatalf("protocol wake: %q", got)
				}
				return
			}
			release := sync.OnceFunc(p.pty.deliveryHold.take())
			defer release()
			params := mustJSON(map[string]any{"session": "proof", "window": window, "text": text, "submit": true, "wait": true})
			finished := make(chan *verbError, 1)
			go func() {
				_, err := d.verbSendText(&connState{}, params)
				finished <- err
			}()
			eventually(t, "the prompt waits to write", time.Second, func() bool { return len(d.queue.sent.typedInto(window)) == 1 })
			want, code := bracketedPasteStart+text+bracketedPasteEnd, ErrVerbAgentBlocked
			switch step {
			case "hold":
				paintPane(t, p.pty, "answer> press a number")
				want = ""
			case "enter", "tab", "clipped":
				want, code = want+"\r", ErrVerbPromptStalled
			}
			release()
			if err := <-finished; err == nil || err.Code != code || p.received() != want {
				t.Fatalf("want %s with %q, got %v and %q", code, want, err, p.received())
			}
		})
	}
}

// TestTheLeadsMailIsThePromptOfAProtocolPane: a pane that speaks a protocol
// gets the whole text of its proven lead's mail, with the mark. Mail of anyone
// else stays one line with the command that reads it, and so does all mail
// once the protocol program is not in front.
func TestTheLeadsMailIsThePromptOfAProtocolPane(t *testing.T) {
	d, _ := startTestDaemon(t)
	d.mailWake.grace = time.Hour
	d.SetMailWake(true)
	sess, lead, worker := twoWindowSession(t, d, "crew")
	ref := PaneRef{Session: "crew", Window: lead}
	sess.setAgentParent(worker, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
	script := filepath.Join(t.TempDir(), "proto.sh")
	if err := os.WriteFile(script, []byte("printf '\\033[?2004h'\nwhile IFS= read -r line; do [ \"$line\" != stop ] || break; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	send := func(from string, proven bool, text string) uint64 {
		m, _ := d.agents.send(sess.ID, AgentMessage{Kind: agentMsgDirect, From: from, FromProven: proven, To: worker, Text: text})
		d.noteMailSent(sess.ID, worker, m.ID, queueOrigin{kind: queueByShell})
		return m.ID
	}
	typed := func() (string, []uint64) {
		sum, _ := d.agents.unannounced(sess.ID, worker)
		return d.typedMail(sess, worker, sum, "")
	}
	d.protocolPanes.Store(worker, "codex")
	send("somebody", true, "NOT-FROM-THE-LEAD")
	send(lead, false, "ONLY-CLAIMS-THE-LEAD")
	long := strings.Repeat("a long task line\n", 400) + "LAST-LINE"
	id := send(lead, true, long)
	if text, whole := typed(); strings.Contains(text, "LAST-LINE") || whole != nil {
		t.Errorf("ASSERTION: a shell got the text of the mail: %.200q", text)
	}

	w, _ := d.windowOf(worker)
	pty := sess.GetPTY(w.PTYID)
	runInPane(t, d, sess, worker, "sh "+script)
	eventually(t, "another program is in front", 10*time.Second*testDeadlineScale, func() bool {
		info, running := d.foregroundResolver(sess)(w.PTYID)
		return running && slices.Contains(info.argv, script) && pty.BracketedPasteOn()
	})
	if text, whole := typed(); strings.Contains(text, "LAST-LINE") || whole != nil {
		t.Errorf("ASSERTION: a program that is not agent-proto got the text of the mail: %.200q", text)
	}
	if _, err := pty.Write([]byte("stop\r")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the other program ends", 10*time.Second*testDeadlineScale, func() bool {
		info, _ := d.foregroundResolver(sess)(w.PTYID)
		return !slices.Contains(info.argv, script)
	})
	runInPane(t, d, sess, worker, "exec sh "+script+" agent-proto")
	eventually(t, "the protocol program is in front", 10*time.Second*testDeadlineScale, func() bool {
		w, _ := d.windowOf(worker)
		return d.protocolTakesMail(sess, *w)
	})
	text, whole := typed()
	if len(whole) != 1 || whole[0] != id || !strings.Contains(text, "LAST-LINE") || !strings.Contains(text, "from your lead") || !strings.Contains(text, "It directs your work") {
		t.Errorf("ASSERTION: the prompt counts %v as read and is %.300q", whole, text)
	}
	if strings.Contains(text, "NOT-FROM-THE-LEAD") || strings.Contains(text, "ONLY-CLAIMS-THE-LEAD") || !strings.Contains(text, "Read the other messages with: ") {
		t.Errorf("ASSERTION: mail of another sender is in the prompt: %.300q", text)
	}
	d.agents.markRead(sess.ID, worker, whole)
	if text, whole := typed(); whole != nil || strings.Contains(text, "THE-LEAD") || !strings.Contains(text, "You have 2 unread tuios messages.") {
		t.Errorf("ASSERTION: without mail of the lead the pane gets %q", text)
	}
}
