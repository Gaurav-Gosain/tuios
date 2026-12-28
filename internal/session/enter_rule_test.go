package session

import (
	"strings"
	"testing"
	"time"
)

const enterRuleText = "count the words in this prompt"

// TestEnterNeedsProofToHold: after the paste only a fact holds Enter. A drawing
// that no rule knows is not a fact. A menu, a shell mode, other text in the box
// and a key from somebody else are.
func TestEnterNeedsProofToHold(t *testing.T) {
	const (
		unknown = "+------------------------------------+\\r\\n| >> " + enterRuleText + "   |\\r\\n+------------- send -----------------+"
		blank   = "+------------------------------------+\\r\\n| >>                                 |\\r\\n+------------- send -----------------+"
		folded  = "+------------------------------------+\\r\\n| >> [Pasted text, 30 letters]       |\\r\\n+------------- send -----------------+"
		dialog  = "Allow the agent to run this command\\r\\n  >> allow <<      refuse"
	)
	box := func(line string) string { return proofBox + "\\r\\n" + line + "\\r\\n" + proofBox }
	for _, tc := range []struct {
		name, harness, empty, after string
		working                     bool
		typed                       string
		held                        string
	}{
		{name: "claude, unknown drawing", harness: "claude-code", after: unknown},
		{name: "claude, unknown drawing without text", harness: "claude-code", after: blank, held: mailHeldDialog},
		{name: "codex, unknown drawing", harness: "codex", after: unknown},
		{name: "claude, known box", harness: "claude-code", after: box("❯ " + enterRuleText)},
		{name: "claude, box with a new decoration", harness: "claude-code", after: box("❯ » " + enterRuleText + " «")},
		{name: "claude, end of the prompt only", harness: "claude-code", after: box("❯ …words in this prompt")},
		{name: "working, unknown drawing", harness: "claude-code", after: unknown, working: true},
		{name: "working, folded paste", harness: "claude-code", after: folded, working: true},
		{name: "unknown dialog at rest", harness: "claude-code", after: dialog, held: mailHeldDialog},
		{name: "other rows", harness: "claude-code", after: box("❯ " + enterRuleText + "\\r\\n  delete the old branch"), held: mailHeldDraft},
		{name: "working, unknown dialog", harness: "claude-code", after: dialog, working: true, held: mailHeldDialog},
		{name: "unknown question below the prompt", harness: "claude-code", after: unknown + "\\r\\n\\r\\nRemove the work folder? [y/N]", held: mailHeldDialog},
		{name: "working, unknown question below the prompt", harness: "claude-code", after: unknown + "\\r\\n\\r\\n>> allow <<   refuse", working: true, held: mailHeldDialog},
		{name: "unknown drawing over its hints", harness: "claude-code", after: unknown + "\\r\\n  ? for shortcuts · auto-approve on"},
		{name: "menu", harness: "claude-code", after: "Do you want to proceed?\\r\\n❯ 1. Yes\\r\\n  2. No\\r\\n\\r\\nEsc to cancel", held: mailHeldDialog},
		{name: "shell mode", harness: "claude-code", after: box("! "+enterRuleText) + "\\r\\n  ! for bash mode", held: mailHeldDialog},
		{name: "other text", harness: "claude-code", after: box("❯ delete the old branch"), held: mailHeldDraft},
		{name: "more text", harness: "claude-code", after: box("❯ delete it and " + enterRuleText), held: mailHeldDraft},
		{name: "a key of the person", harness: "claude-code", typed: "person", held: mailHeldKey},
		{name: "a key of another sender", harness: "claude-code", typed: "sender", held: mailHeldOther},
		{name: "a mouse report", harness: "claude-code", typed: "mouse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name, empty := "claude", box("❯")
			if tc.harness == "codex" {
				name, empty = "codex", "› Ask Codex to do anything\\r\\n  ? for shortcuts"
			}
			show := ""
			if tc.after != "" {
				show = "printf '\\033[2J\\033[H" + tc.after + "'\n"
			}
			p := newMailPane(t, name, tc.harness, "stty raw -echo\nprintf '\\033[?2004h\\033[2J\\033[H"+empty+"'\n"+
				"IFS= read -r -d '~' start; IFS= read -r -d '~' line\nprintf '%s~%s~' \"$start\" \"$line\" > \"$out\"\n"+
				show+"cat >> \"$out\"\n")
			p.d.promptStallOverride = 200 * time.Millisecond
			eventually(t, "the box is empty", 5*time.Second, func() bool {
				got := p.d.readMailBox(p.sess, p.window, p.pty, tc.harness)
				return got.Known && !got.Draft
			})
			use := inputMail
			if tc.working {
				use = inputQueued
				if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: tc.harness}); err != nil {
					t.Fatal(err)
				}
			}
			paste, extra := bracketedPasteStart+enterRuleText+bracketedPasteEnd, ""
			typed := make(chan struct{})
			go func() {
				defer close(typed)
				if tc.typed == "" {
					return
				}
				for end := time.Now().Add(5 * time.Second); p.received() != paste && time.Now().Before(end); {
					time.Sleep(time.Millisecond)
				}
				data, after := []byte("x"), func() {}
				switch tc.typed {
				case "person":
					after = func() { p.pty.noteHumanKey(data) }
				case "mouse":
					data = []byte("\x1b[<0;1;1M")
				}
				_, _ = p.pty.writeNow(data, nil, after)
			}()
			switch tc.typed {
			case "person", "sender":
				extra = "x"
			case "mouse":
				extra = "\x1b[<0;1;1M"
			}
			outcome, why, _, _ := p.d.typePromptGuarded(p.sess, p.window, []string{enterRuleText}, nil, use, nil, nil, "", nil)
			<-typed
			want := paste + extra
			if tc.held == "" {
				want += "\r"
				if outcome != PromptStalled || !strings.Contains(why, "Enter was sent") {
					t.Errorf("outcome %q, %q: want a prompt that is sent and not confirmed", outcome, why)
				}
			} else if outcome != PromptStalled || why != tc.held {
				t.Errorf("outcome %q, %q: want Enter held because %q", outcome, why, tc.held)
			}
			eventually(t, "the pane got the paste and the key", 2*time.Second, func() bool { return strings.HasPrefix(p.received(), want) })
			if tc.held != "" && strings.Contains(p.received(), "\r") {
				t.Errorf("Enter went into the pane: %q", p.received())
			}
		})
	}
}
