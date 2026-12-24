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
                   auto · Gemini Neon · high`, `"\x1b[A\r"`, `"\r"`},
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
		{"   No, start without it\n ❯ Yes, add it\n", `"\r"`, `"\x1b[A\r"`},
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

// TestCursorMenusHandleAnExtraRow checks trust, add-folder, goose and Claude
// Code MCP elicitation menus across every cursor row, including when a menu has
// one more row than expected. Deny never approves and approve never denies.
//
// Negative control: before readTrust and readGoose measured row positions and
// before the MCP elicitation rule split by cursor, 3-row trust menus moved one
// row onto the extra option, 5-row goose menus were unanswerable, and MCP
// elicitation declared approve = ["enter"] when the cursor sat on Decline.
func TestCursorMenusHandleAnExtraRow(t *testing.T) {
	reg := bundledRegistry(t)

	t.Run("antigravity trust 3 rows", func(t *testing.T) {
		head := "Do you trust the contents of this project?\nAntigravity CLI requires permission to read, edit, and execute files here.\n"
		foot := "\n  ↑/↓ Navigate · enter Confirm"
		opts := []string{"Yes, I trust this folder", "Yes, always trust this workspace", "No, exit"}
		var prompts []Prompt
		for cur := range opts {
			var rows []string
			for i, o := range opts {
				if i == cur {
					rows = append(rows, "> "+o)
				} else {
					rows = append(rows, "  "+o)
				}
			}
			p := screenPrompt(t, reg, "antigravity", strings.Split(head+strings.Join(rows, "\n")+foot, "\n"))
			prompts = append(prompts, p)
			app, err := p.Resolve(ActionApprove, "")
			if err != nil || string(app.Move) != rowMovement(cur+1, 1) || string(app.Keys) != "\r" {
				t.Errorf("cursor %d approve = move %q keys %q err %v", cur+1, app.Move, app.Keys, err)
			}
			den, err := p.Resolve(ActionDeny, "")
			if err != nil || string(den.Move) != rowMovement(cur+1, 3) || string(den.Keys) != "\r" {
				t.Errorf("cursor %d deny = move %q keys %q err %v", cur+1, den.Move, den.Keys, err)
			}
		}
		if !prompts[0].SameMenu(prompts[1]) || !prompts[0].SameMenu(prompts[2]) {
			t.Error("SameMenu rejected cursor movement across 3-row Antigravity trust menu")
		}
	})

	t.Run("claude trust 3 rows", func(t *testing.T) {
		head := "────────────────────────────────────\n Trust this repository?\n /home/u/src/app\n Files here can run code without asking. Learn more\n"
		foot := "\n enter to confirm · esc to cancel"
		opts := []string{"No, exit", "Yes, once", "Yes, I trust this repository"}
		for cur := range opts {
			var rows []string
			for i, o := range opts {
				if i == cur {
					rows = append(rows, " ❯ "+o)
				} else {
					rows = append(rows, "   "+o)
				}
			}
			p := screenPrompt(t, reg, "claude-code", strings.Split(head+strings.Join(rows, "\n")+foot, "\n"))
			if !p.FolderTrust || p.Asks != harness.AsksStartup {
				t.Errorf("cursor %d: folder trust %v asks %q", cur+1, p.FolderTrust, p.Asks)
			}
			app, err := p.Resolve(ActionApprove, "")
			if err != nil || string(app.Move) != rowMovement(cur+1, 3) || string(app.Keys) != "\r" {
				t.Errorf("cursor %d approve = move %q keys %q err %v", cur+1, app.Move, app.Keys, err)
			}
			den, err := p.Resolve(ActionDeny, "")
			if err != nil || len(den.Move) != 0 || string(den.Keys) != "\x1b" {
				t.Errorf("cursor %d deny = move %q keys %q err %v", cur+1, den.Move, den.Keys, err)
			}
		}
	})

	t.Run("claude add-folder 3 rows", func(t *testing.T) {
		head := "────────────────────────────────────\n Adding a new directory:\n /home/u/notes\n"
		foot := "\n enter to confirm · esc to exit"
		opts := []string{"No, start without it", "Yes, for this turn", "Yes, add it"}
		for cur := range opts {
			var rows []string
			for i, o := range opts {
				if i == cur {
					rows = append(rows, " ❯ "+o)
				} else {
					rows = append(rows, "   "+o)
				}
			}
			p := screenPrompt(t, reg, "claude-code", strings.Split(head+strings.Join(rows, "\n")+foot, "\n"))
			app, err := p.Resolve(ActionApprove, "")
			if err != nil || string(app.Move) != rowMovement(cur+1, 3) || string(app.Keys) != "\r" {
				t.Errorf("cursor %d approve = move %q keys %q err %v", cur+1, app.Move, app.Keys, err)
			}
			den, err := p.Resolve(ActionDeny, "")
			if err != nil || string(den.Move) != rowMovement(cur+1, 1) || string(den.Keys) != "\r" {
				t.Errorf("cursor %d deny = move %q keys %q err %v", cur+1, den.Move, den.Keys, err)
			}
		}
	})

	t.Run("goose 5 rows", func(t *testing.T) {
		opts := []string{"Allow (Allow the tool call once)", "Always Allow", "Allow for Session", "Deny", "Cancel"}
		var prompts []Prompt
		for cur := range opts {
			lines := []string{"command: echo hi", "◆  Goose would like to call the above tool, do you allow?"}
			for i, o := range opts {
				mark := "○"
				if i == cur {
					mark = "●"
				}
				lines = append(lines, "│  "+mark+" "+o)
			}
			lines = append(lines, "└")
			p := screenPrompt(t, reg, "goose", lines)
			prompts = append(prompts, p)
			app, err := p.Resolve(ActionApprove, "")
			if err != nil || string(app.Move) != rowMovement(cur+1, 1) || string(app.Keys) != "\r" {
				t.Errorf("cursor %d approve = move %q keys %q err %v", cur+1, app.Move, app.Keys, err)
			}
			den, err := p.Resolve(ActionDeny, "")
			if err != nil || string(den.Move) != rowMovement(cur+1, 4) || string(den.Keys) != "\r" {
				t.Errorf("cursor %d deny = move %q keys %q err %v", cur+1, den.Move, den.Keys, err)
			}
		}
		if !prompts[0].SameMenu(prompts[3]) {
			t.Error("SameMenu rejected cursor movement across 5-row goose menu")
		}
	})

	t.Run("claude mcp elicitation manifest keys", func(t *testing.T) {
		decline := []string{
			"  MCP server “demo” requests your input",
			"  Use blue?",
			"    Accept  ❯ Decline",
			"  ↑/↓ to navigate · esc to cancel",
		}
		state, rule, ok := reg.Classify("claude-code", decline)
		if !ok || state != "needs_input" {
			t.Fatalf("classify = %q %v", state, ok)
		}
		kb, err := reg.Lookup("claude-code").Screen.Rule[rule].Answers.Approve.KeyBytes()
		if err != nil || string(kb) != "\x1b[D\r" {
			t.Errorf("decline-cursor rule %d approve keys = %q %v, want left+enter", rule, kb, err)
		}
		p := screenPrompt(t, reg, "claude-code", decline)
		app, err := p.Resolve(ActionApprove, "")
		if err != nil || string(app.Move) != "\x1b[D" || string(app.Keys) != "\r" {
			t.Errorf("resolve approve on Decline = move %q keys %q err %v", app.Move, app.Keys, err)
		}
	})
}
