package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"tuios.dev/vt"
)

func recordedPane(t *testing.T, file string, index int) string {
	t.Helper()
	data, err := os.ReadFile("../../harness/testdata/screens/" + file + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	frames := strings.Split(string(data), "\n=====\n")
	if index >= len(frames) {
		t.Fatalf("no frame %d in %s", index, file)
	}
	_, body, ok := strings.Cut(frames[index], "\n---\n")
	if !ok {
		t.Fatalf("no screen in %s", file)
	}
	return strings.ReplaceAll(strings.TrimRight(body, "\n"), "\n", "\r\n")
}

func recordedAgent(t *testing.T, exe string) *mailPane {
	t.Helper()
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	d.mailWake.grace, d.queue.rest, d.queue.quiet = 20*time.Millisecond, 20*time.Millisecond, 20*time.Millisecond
	d.queue.log = &messageLog{}
	d.SetMailWake(true)
	s, lead, window := twoWindowSession(t, d, "proof")
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	name := filepath.Join(bin, exe)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	testutil.CopyBash(t, name)
	p := &mailPane{d: d, sess: s, lead: lead, window: window, got: filepath.Join(dir, "got"), pty: s.GetPTY(ptyIDOfWindow(t, s, window))}
	if err := p.pty.Resize(132, 40); err != nil {
		t.Fatal(err)
	}
	runInPane(t, d, s, window, name+" -c 'stty raw -echo; printf \"\\033[?2004hinput %s\" opens; cat > "+p.got+"; :'")
	inFront(t, d, s, window, p.got)
	eventually(t, "the program reads input", 5*time.Second, func() bool { return p.pty.BracketedPasteOn() && paneShows(t, d, s, window, "input opens") })
	p.pty.setScreenLook(nil)
	p.pty.stopScreenSettle()
	return p
}

func TestMailWakesAtRecordedPrompt(t *testing.T) {
	for _, tc := range []struct {
		harness, exe, file, question, busy string
		idleIndex, busyIndex               int
	}{
		{"codex", "codex", "codex-0.179.0", "codex-question", "codex-0.179.0", 1, 2},
		{"antigravity", "agy", "antigravity-1.6.2", "antigravity-question", "antigravity-1.6.2", 3, 2},
		{"opencode", "opencode", "opencode-idle", "opencode-permission", "opencode-working", 0, 0},
	} {
		t.Run(tc.harness, func(t *testing.T) {
			p := recordedAgent(t, tc.exe)
			d, s, window := p.d, p.sess, p.window
			report := func(state AgentState) {
				t.Helper()
				if _, ok, err := s.ApplyAgentReport(window, AgentReport{State: state, Source: AgentSourceStall, Harness: tc.harness}); err != nil || !ok {
					t.Fatalf("report %s: %v %v", state, ok, err)
				}
			}
			report(AgentStateIdle)
			idle := recordedPane(t, tc.file, tc.idleIndex)
			draft := map[string]string{
				"codex":       recordedPane(t, "codex-idle-draft-status-line", 0),
				"antigravity": recordedPane(t, "antigravity-1.6.2", 6),
				"opencode":    strings.Replace(idle, "Ask anything… \"Fix a TODO in the codebase\"", "a draft", 1),
			}[tc.harness]
			for label, screen := range map[string]string{
				"question": recordedPane(t, tc.question, 0),
				"working":  recordedPane(t, tc.busy, tc.busyIndex),
				"draft":    draft,
			} {
				paintPane(t, p.pty, screen)
				if why, _ := d.mailProof(s, window); why == "" {
					t.Errorf("mail can go to a %s screen", label)
				}
			}
			paintPane(t, p.pty, idle)
			if why, _ := d.mailProof(s, window); why != "" {
				t.Fatalf("mail held at empty box: %s", why)
			}
			report(AgentStateUnknown)
			s.idle.noteHarnessSeen(window, tc.harness, 0, time.Now().Add(-time.Minute))
			p.mail("Please check the build.")
			eventually(t, "the agent takes its mail at the visible idle prompt", 4*time.Second, func() bool {
				return strings.HasSuffix(p.received(), bracketedPasteEnd+"\r")
			})
			if got := p.received(); strings.Count(got, "Please check the build.") != 1 {
				t.Fatalf("mail = %q", got)
			}
			p.waiting(t)
			if _, ok, err := s.ApplyAgentReport(window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: tc.harness}); err != nil || !ok {
				t.Fatalf("working report: %v %v", ok, err)
			}
			eventually(t, "the agent accepted the message", 2*time.Second, func() bool {
				return len(d.agents.unreadFor(s.ID, window)) == 0
			})
		})
	}
}

func TestMailLeavesAnEarlierPasteInTheBox(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	paintPane(t, p.pty, "› unfinished line\r\n  ? for shortcuts")
	p.pty.noteOwnText(0)
	p.mail("Please check the build.")
	eventually(t, "mail waits behind the earlier paste", 5*time.Second, p.toldLead(mailHeldDraft))
	if got := p.received(); got != "" {
		t.Fatalf("mail sent keys to the draft: %q", got)
	}
	p.waiting(t)
}

func TestDraftLooksLikeAHint(t *testing.T) {
	agy := recordedPane(t, "antigravity-1.6.2", 3)
	open := recordedPane(t, "opencode-idle", 0)
	claude := recordedPane(t, "claude-code-idle", 0)
	for _, tc := range []struct{ id, exe, draft, empty string }{
		{"claude-code", "claude", strings.Replace(claude, "❯", "❯ Press up to edit queued messages", 1), claude},
		{"crush", "crush", "> Ready!\r\n:::\r\n / or ctrl+p commands", ">\r\n:::\r\n / or ctrl+p commands"},
		{"letta", "@letta-ai/letta-code/letta", "› Try \"explain this codebase\"", "›"},
		{"omp", "omp", strings.Replace(recordedPane(t, "omp-rule", 0), "⇧⇥", "Shift+Tab", 1), recordedPane(t, "omp-rule", 1)},
		{"codex", "codex", recordedPane(t, "codex-0.179.0", 1), "› \x1b[2mAsk Codex to do anything\x1b[0m\r\n  ? for shortcuts"},
		{"antigravity", "agy", strings.Replace(agy, "\r\n>\r\n", "\r\n> Trade mode: keep this draft (shift+tab to cycle)\r\n", 1), agy},
		{"opencode", "opencode", strings.Replace(open, "Fix a TODO in the codebase", "unfinished real work", 1), strings.Replace(open, "Ask anything… \"Fix a TODO in the codebase\"", "", 1)},
	} {
		t.Run(tc.id, func(t *testing.T) {
			p := recordedAgent(t, tc.exe)
			p.d.promptStallOverride = 100 * time.Millisecond
			if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: tc.id}); err != nil || !ok {
				t.Fatalf("idle report: %v %v", ok, err)
			}
			at := time.Now().Add(-5 * time.Second).UnixNano()
			p.pty.humanKeyAt.Store(at)
			p.pty.humanDraftAt.Store(at)
			paintPane(t, p.pty, tc.empty)
			if why, _ := p.d.mailProof(p.sess, p.window); why != "" {
				t.Fatalf("held empty prompt: %s", why)
			}
			paintPane(t, p.pty, tc.draft)
			_, err := p.d.verbSendText(&connState{}, mustJSON(map[string]any{
				"session": "proof", "window": p.window, "text": "work", "submit": true, "wait": true,
			}))
			if err == nil || err.Code != ErrVerbAgentBlocked || !strings.Contains(err.Message, "draft") {
				t.Errorf("checked send into a visible draft: %v", err)
			}
			p.mail("keep this unread")
			eventually(t, "the queue sees the draft", 2*time.Second, func() bool {
				return p.d.queue.draftHeld(p.window) || strings.Contains(p.received(), "keep this unread")
			})
			p.waiting(t)
			if got := p.received(); got != "" {
				t.Fatalf("the draft received %q", got)
			}
		})
	}
}

func TestDraftHoldRecordedScreens(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct {
		harness, file string
		frame         int
		empty, draft  string
	}{
		{"codex", "codex-0.179.0", 1, "› Ask Codex to do anything", "› h"},
		{"claude-code", "claude-code-idle", 0, "❯", "❯ h"},
		{"opencode", "opencode-idle", 0, "Ask anything… \"Fix a TODO in the codebase\"", "h"},
		{"gemini-cli", "gemini-cli-idle", 0, "", ""},
	} {
		t.Run(tc.harness, func(t *testing.T) {
			p := &PTY{terminal: vt.NewEmulator(132, 40)}
			screen := recordedPane(t, tc.file, tc.frame)
			paintPane(t, p, screen)
			rows, shown := p.tailShown(40)
			if b := reg.ReadMailBox(tc.harness, rows, shown, 0); b.Draft || b.Known != (tc.harness != "gemini-cli") {
				t.Errorf("idle screen: %+v", b)
			}
			if tc.draft == "" {
				return
			}
			paintPane(t, p, strings.Replace(screen, tc.empty, tc.draft, 1))
			rows, shown = p.tailShown(40)
			if b := reg.ReadMailBox(tc.harness, rows, shown, 0); !b.Known || !b.Draft {
				t.Errorf("one letter in the prompt box: %+v", b)
			}
		})
	}
}
