package harness

import (
	"strings"
	"testing"

	"tuios.dev/harness"
)

// TestStartupPromptsAreAnsweredByMeasuredKeys holds the start-up rules to the
// keys measured on the live programs, and to the kind a lead answers by. A key
// sent to the wrong row trusts a folder or its hooks, so each row the cursor
// can be on is its own case.
func TestStartupPromptsAreAnsweredByMeasuredKeys(t *testing.T) {
	reg := bundledRegistry(t)
	for _, c := range []struct {
		name, harness, screen, approve, deny string
	}{
		{"codex folder", "codex", `  Trust this folder? Codex can read, edit, and run files here, subject to your permission
  settings. Folder settings can run code automatically, even without a model request. Continue
  only if you trust these files. Your trust decision will be saved.
› 1. Trust and continue
  2. Back to Agent Command Center
  enter continue · esc back · ^c quit`, `"1\r"`, `"\x1b"`},
		{"codex hooks", "codex", `  Hooks need review
  1 hook is new or changed.
  Hooks can run outside the sandbox after you trust them.
› 1. Review hooks
  2. Trust all and continue
  3. Continue without trusting (hooks won't run)
  enter confirm · esc skip`, `"2\r"`, `"3"`},
		{"antigravity on yes", "antigravity", `Do you trust the contents of this project?
Antigravity CLI requires permission to read, edit, and execute files here.
> Yes, I trust this folder
  No, exit
  ↑/↓ Navigate · enter Confirm
                   auto · Gemini Neon · high`, `"\r"`, `"\x1b[B\r"`},
		{"antigravity on no", "antigravity", `Do you trust the contents of this project?
Antigravity CLI requires permission to read, edit, and execute files here.
  Yes, I trust this folder
> No, exit
  ↑/↓ Navigate · enter Confirm
                   auto · Gemini Neon · high`, `"\x1b[B\r"`, `"\r"`},
		{"claude on no", "claude-code", `────────────────────────────────────
 Trust this repository?
 /home/u/src/app
 Files here can run code without asking. Learn more
 ❯ No, exit
   Yes, I trust this repository
 enter to confirm · esc to cancel`, `"\x1b[B\r"`, `"\x1b"`},
		{"claude on yes", "claude-code", `────────────────────────────────────
 Trust this repository?
 /home/u/src/app
 Files here can run code without asking. Learn more
   No, exit
 ❯ Yes, I trust this repository
 enter to confirm · esc to cancel`, `"\r"`, `"\x1b"`},
		{"claude folder on no", "claude-code", `────────────────────────────────────
 Trust this folder?
 /home/u/src/new
 Files here can run code without asking. Learn more
 ❯ No, exit
   Yes, I trust this folder
 enter to confirm · esc to cancel`, `"\x1b[B\r"`, `"\x1b"`},
		{"claude folder on yes", "claude-code", `────────────────────────────────────
 Trust this folder?
 /home/u/src/new
 Files here can run code without asking. Learn more
   No, exit
 ❯ Yes, I trust this folder
 enter to confirm · esc to cancel`, `"\r"`, `"\x1b"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := screenPrompt(t, reg, c.harness, strings.Split(c.screen, "\n"))
			if p.Asks != harness.AsksStartup || p.Kind != PromptKindApproval {
				t.Fatalf("asks %q kind %q, want a start-up approval", p.Asks, p.Kind)
			}
			if want := !strings.Contains(c.name, "hooks"); p.FolderTrust != want {
				t.Errorf("folder trust %v, want %v", p.FolderTrust, want)
			}
			if got := sent(t, p, ActionApprove, ""); got != c.approve {
				t.Errorf("approve sends %s, want %s", got, c.approve)
			}
			if got := sent(t, p, ActionDeny, ""); got != c.deny {
				t.Errorf("deny sends %s, want %s", got, c.deny)
			}
		})
	}
}

// TestAddingAFolderIsForThePerson: the folder is not the one the agent starts
// in, so the prompt carries neither the start-up mark nor folder trust, and no
// starts without the folder instead of ending the agent.
func TestAddingAFolderIsForThePerson(t *testing.T) {
	const head = `────────────────────────────────────
 Adding a new directory:
 /home/u/notes
 This session hasn't worked here before. Is this a directory you created or one you trust?
 Learn more
`
	reg := bundledRegistry(t)
	for _, c := range []struct{ rows, approve, deny string }{
		{" ❯ No, start without it\n   Yes, add it\n", `"\x1b[B\r"`, `"\r"`},
		{"   No, start without it\n ❯ Yes, add it\n", `"\r"`, `"\x1b[B\r"`},
	} {
		p := screenPrompt(t, reg, "claude-code", strings.Split(head+c.rows+" enter to confirm · esc to exit", "\n"))
		if p.Asks != "" || p.FolderTrust || p.Kind != PromptKindApproval {
			t.Fatalf("asks %q, folder trust %v, kind %q: want an approval for the person", p.Asks, p.FolderTrust, p.Kind)
		}
		if got := sent(t, p, ActionApprove, ""); got != c.approve {
			t.Errorf("approve sends %s, want %s", got, c.approve)
		}
		if got := sent(t, p, ActionDeny, ""); got != c.deny {
			t.Errorf("deny sends %s, want %s", got, c.deny)
		}
	}
}

// TestToolApprovalsSayTheyAreForATool: a lead that may answer tool prompts
// reads this word, and a rule without it leaves the prompt to the person.
func TestToolApprovalsSayTheyAreForATool(t *testing.T) {
	p := screenPrompt(t, bundledRegistry(t), "claude-code", claudeApproval)
	if p.Asks != harness.AsksTool {
		t.Fatalf("asks %q, want tool", p.Asks)
	}
}
