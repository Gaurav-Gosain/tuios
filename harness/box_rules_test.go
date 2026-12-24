package harness

import (
	"strings"
	"testing"
)

type boxRuleScreen struct {
	name   string
	rows   string
	faint  string
	takes  bool
}

type boxRuleSuite struct {
	harness string
	cases   []boxRuleScreen
}

func splitBoxScreen(rows, faint string) (screen, shown []string) {
	screen = fixtureTail(strings.Split(rows, "\n"), len(strings.Split(rows, "\n")))
	if faint == "" {
		return screen, nil
	}
	shown = make([]string, len(screen))
	blank := strings.Repeat(" ", len([]rune(faint)))
	for i, line := range screen {
		shown[i] = strings.TrimRight(strings.ReplaceAll(line, faint, blank), " ")
	}
	return screen, shown
}

func mailTakesScreen(r *Registry, id string, screen, shown []string) bool {
	tail := screen
	if n := r.ScreenLines(id); n > 0 && len(tail) > n {
		tail = tail[len(tail)-n:]
	}
	if state, _, ok := r.Classify(id, tail); ok && (state == "working" || state == "needs_input") {
		return false
	}
	if !r.HasBoxRule(id) {
		return true
	}
	box := r.ReadMailBox(id, screen, shown, 0)
	return box.Known && !box.Draft && !box.Form
}

func registryWithoutBoxRule(r *Registry, id string) *Registry {
	out := &Registry{manifests: make([]*Manifest, len(r.manifests))}
	for i, m := range r.manifests {
		cp := *m
		if cp.ID == id {
			cp.Box = BoxRule{}
		}
		out.manifests[i] = &cp
	}
	return out
}

const (
	testRule44 = "────────────────────────────────────────────"
	testHalfUp = "╻▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄"
	testHalfDn = "╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀"
	testTopRnd = "╭──────────────────────────────────────────────╮"
	testBotRnd = "╰──────────────────────────────────────────────╯"
)

var promptBoxRuleSuites = []boxRuleSuite{
	{
		harness: "opencode",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "     Build · Fake · 72ms · 714.3 tok/s\n  ┃\n  ┃\n  ┃\n  ┃  Build · Fake Fake\n  " + testHalfDn + "\n  ~/x                                               14 (0%)  ctrl+p commands",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "     Build · Fake · 72ms · 714.3 tok/s\n  ┃\n  ┃  hello there\n  ┃\n  ┃  Build · Fake Fake\n  " + testHalfDn + "\n  ~/x                                               14 (0%)  ctrl+p commands",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "     Done    Search commands                                  esc\n     Buil    Suggested\n         ┃   Switch session                              ctrl+x l\n  ┃\n  ┃\n  ┃\n  ┃  Build · Fake Fake\n  " + testHalfDn + "\n  ~/x                                      shift+tab agents  ctrl+p commands",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "  ┃\n  ┃  Run a command… \"pwd\"\n  ┃\n  ┃  Shell\n  " + testHalfDn + "\n  ~/x                                                    esc exit shell mode",
				takes: false,
			},
			{
				name:  "question",
				rows:  "             ┃  △ Permission required\n             ┃  $ go test ./...\n             ┃  Allow once   Allow always   Reject\n             " + testHalfDn + "\n             ⇆ tab  ↑↓ select  enter confirm  esc dismiss",
				takes: false,
			},
			{
				name:  "working",
				rows:  "  Thinking: reading the session package\n  ┃\n  ┃  Ask anything… \"Fix a TODO in the codebase\"\n  ┃\n  ┃  Build · Fake Fake\n  " + testHalfDn + "\n   ⬝⬝⬝⬝■■■■  esc interrupt                         tab agents  ctrl+p commands",
				takes: false,
			},
		},
	},
	{
		harness: "pi",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  testRule44 + "\n\n" + testRule44 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: true,
			},
			{
				name:  "draft",
				rows:  testRule44 + "\nhello there\n" + testRule44 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "  Select model\n  ↑↓ navigate · enter select · esc close\n" + testRule44 + "\n\n" + testRule44 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  testRule44 + "\n!\n" + testRule44 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: false,
			},
			{
				name:  "question",
				rows:  " Which color?\n → Blue\n   Green\n ↑↓ navigate  enter select  escape/ctrl+c cancel",
				takes: false,
			},
			{
				name:  "working",
				rows:  " now slowly\n ⠧ Working...\n" + testRule44 + "\n\n" + testRule44 + "\n~/x\n↑9 ↓5 0.0%/128k (auto)                                             (fake) fake",
				takes: false,
			},
		},
	},
	{
		harness: "crush",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "   Done. All is well.\n   > Ready...\n :::\n :::\n  ▼ NORMAL   tab change focus • / or ctrl+p commands • shift+tab mode …",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "   Done. All is well.\n   > hello there\n :::\n :::\n  ▼ NORMAL   tab change focus • ctrl+p commands • shift+tab mode …",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  " ╭────────────╮\n │ Quit?      │\n ╰────────────╯\n   > Ready...\n :::\n :::\n  ▼ NORMAL   tab change focus • / or ctrl+p commands • shift+tab mode …",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "  !  Run a shell command\n :::\n :::\n  ▼ NORMAL   tab change focus • / or ctrl+p commands • shift+tab mode …",
				takes: false,
			},
			{
				name:  "question",
				rows:  "Use blue?\n   Yes       No\n←/→ switch • enter confirm • y yes • n no",
				takes: false,
			},
			{
				name:  "working",
				rows:  "   !16cB1d9#df8*6! 4s\n   > Working!\n :::\n :::\n  ▼ NORMAL   esc cancel • tab focus chat • shift+tab mode …",
				takes: false,
			},
		},
	},
	{
		harness: "copilot",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  " ~/x\n" + testHalfUp + "\n┃\n" + testHalfDn + "\n Interactive · Manual Approval · / commands · ? help · tab next tab",
				takes: true,
			},
			{
				name:  "draft",
				rows:  " ~/x\n" + testHalfUp + "\n┃ hello there\n" + testHalfDn + "\n Interactive · Manual Approval · @ files · # issues",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  " /help show full help · ctrl+c cancel\n" + testHalfUp + "\n┃\n" + testHalfDn + "\n any key close help",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  " ~/x\n" + testHalfUp + "\n┃ Execute shell command\n" + testHalfDn + "\n Shell · Manual Approval · / commands · tab next tab   · esc exit shell mode",
				takes: false,
			},
			{
				name:  "question",
				rows:  "Choose a model\n  Model A\n  Model B\n↑/↓ to navigate · enter to select · esc to cancel",
				takes: false,
			},
			{
				name:  "working",
				rows:  "● Reading src/main.go\n∙ Thinking (Esc to cancel)",
				takes: false,
			},
		},
	},
	{
		harness: "gemini-cli",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "✦ The tests pass.\n" + testTopRnd + "\n│ >   Type your message or @path/to/file       │\n" + testBotRnd + "\n~/dev/tuios (main*)  gemini-2.5-pro (98% context left)",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "✦ The tests pass.\n" + testTopRnd + "\n│ >   fix the flaky test                       │\n" + testBotRnd + "\n~/dev/tuios (main*)  gemini-2.5-pro (98% context left)",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "✦ The tests pass.\n" + testTopRnd + "\n│ >   Type your message or @path/to/file       │\n" + testBotRnd + "\n  ↑/↓ to navigate · enter to select · esc to close",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "✦ The tests pass.\n" + testTopRnd + "\n│ !   ls -la                                   │\n" + testBotRnd + "\n~/dev/tuios (main*)  gemini-2.5-pro (98% context left)",
				takes: false,
			},
			{
				name:  "question",
				rows:  "│ Allow execution of: 'go'?           │\n│   1. Yes, allow once                │\n│ ● 2. Yes, allow always ...          │\n│   3. No, suggest changes (esc)      │",
				takes: false,
			},
			{
				name:  "working",
				rows:  "⠏ Thinking about the test layout (esc to cancel, 4s)\n" + testTopRnd + "\n│ >   Type your message or @path/to/file       │\n" + testBotRnd + "\n~/dev/tuios (main*)  gemini-2.5-pro (98% context left)",
				takes: false,
			},
		},
	},
	{
		harness: "qwen",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "  The build is green.\n> Type your message or @path/to/file",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "  The build is green.\n> fix the flaky test",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "  Commands\n  ↑/↓ to navigate · enter to select · esc to close\n> Type your message or @path/to/file",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "  The build is green.\n" + testTopRnd + "\n│ !   ls -la                                   │\n" + testBotRnd,
				takes: false,
			},
			{
				name:  "question",
				rows:  "  Which package should I start with?\n› 1. internal/session\n  2. internal/harness\n↑/↓: move · Enter: select",
				takes: false,
			},
			{
				name:  "working",
				rows:  "⠹ Reading files (12s · esc to cancel)\n" + testTopRnd + "\n│ >   Type your message or @path/to/file       │\n" + testBotRnd,
				takes: false,
			},
		},
	},
	{
		harness: "cline",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "  The test now allocates its buffer per case.\n" + testRule44 + "\n❯\n" + testRule44 + "\n  Plan/Act (Tab) · Shift+Tab auto-approve",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "  The test now allocates its buffer per case.\n" + testRule44 + "\n❯ fix the flaky test\n" + testRule44 + "\n  Plan/Act (Tab) · Shift+Tab auto-approve",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "  Commands\n  ↑/↓ to navigate · enter to select · esc to close\n" + testRule44 + "\n❯\n" + testRule44 + "\n  Plan/Act (Tab) · Shift+Tab auto-approve",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "  The test now allocates its buffer per case.\n" + testRule44 + "\n! ls\n" + testRule44 + "\n  Plan/Act (Tab) · Shift+Tab auto-approve",
				takes: false,
			},
			{
				name:  "question",
				rows:  "  Which color?\n    Blue\n  ❯ Green\n    Red\n    Type a response...\n  ↑/↓ navigate, Enter to select, 1-3 to pick",
				takes: false,
			},
			{
				name:  "working",
				rows:  "  > fix the flaky test\n  ⠼ Reading src/main.go",
				takes: false,
			},
		},
	},
	{
		harness: "devin",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "  The test now allocates its buffer per case.\n❭\n  context: 12% · opus",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "  The test now allocates its buffer per case.\n❭ fix the flaky test\n  context: 12% · opus",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "  Commands\n  ↑/↓ to navigate · enter to select · esc to close\n❭\n  context: 12% · opus",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "  The test now allocates its buffer per case.\n! ls\n  context: 12% · opus",
				takes: false,
			},
			{
				name:  "question",
				rows:  "  exec go test ./...\n  Approve once   Select   Confirm   Esc cancel",
				takes: false,
			},
			{
				name:  "working",
				rows:  "  Reading src/main.go\n❭ Guide Devin while it works",
				takes: false,
			},
		},
	},
	{
		harness: "kiro",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "  Done. The stack deploys to us-east-1.\n> Ask a question or describe a task ↵",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "  Done. The stack deploys to us-east-1.\n> fix the flaky test",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "  Done. The stack deploys to us-east-1.\n> Ask a question or describe a task ↵\nesc to close",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "  Done. The stack deploys to us-east-1.\n! ls",
				takes: false,
			},
			{
				name:  "question",
				rows:  "  Which region should the stack deploy to?\n  ↑↓ to navigate · enter to submit · esc to cancel",
				takes: false,
			},
			{
				name:  "working",
				rows:  "  Reading src/main.go\n  Kiro is working · type to steer · ctrl+s to queue",
				takes: false,
			},
		},
	},
	{
		harness: "claude-code",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "⏺ Done.\n" + testRule44 + "\n❯\n" + testRule44 + "\n  ? for shortcuts",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "⏺ Done.\n" + testRule44 + "\n❯ fix the flaky test\n" + testRule44 + "\n  ? for shortcuts",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "⏺ Done.\n" + testRule44 + "\n❯\n" + testRule44 + "\n  ↑/↓ to navigate · enter to select · esc to close",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "⏺ Done.\n" + testRule44 + "\n!\n" + testRule44 + "\n  ! for bash mode",
				takes: false,
			},
			{
				name:  "question",
				rows:  " Do you want to proceed?\n ❯ 1. Yes\n   2. No\n Esc to cancel · Tab to amend",
				takes: false,
			},
			{
				name:  "working",
				rows:  "✻ Thinking… (12s · ↑ 1.2k tokens)\n" + testRule44 + "\n❯\n" + testRule44 + "\n  ⏵⏵ auto mode on (shift+tab to cycle) · esc to interrupt",
				takes: false,
			},
		},
	},
	{
		harness: "codex",
		cases: []boxRuleScreen{
			{
				name:  "empty",
				rows:  "• All tests pass.\n› Ask Codex to do anything\n  ? for shortcuts                        100% context left",
				faint: "Ask Codex to do anything",
				takes: true,
			},
			{
				name:  "draft",
				rows:  "• All tests pass.\n› fix the flaky test\n  ? for shortcuts                        100% context left",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "• All tests pass.\n› Ask Codex to do anything\n  ↑/↓ to navigate · enter to select · esc to close",
				faint: "Ask Codex to do anything",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  "• All tests pass.\n!\n  ? for shortcuts                        100% context left",
				takes: false,
			},
			{
				name:  "question",
				rows:  "Would you like to run the following command?\n› 1. Yes, proceed (y)\n  2. No\nPress enter to confirm or esc to cancel",
				takes: false,
			},
			{
				name:  "working",
				rows:  "• Working (12s • esc to interrupt)\n› Ask Codex to do anything\n  ? for shortcuts                        98% context left",
				faint: "Ask Codex to do anything",
				takes: false,
			},
		},
	},
}

// TestPromptBoxRulesTable checks every box rule against empty, draft, open
// menu, shell mode, question and working screens.
func TestPromptBoxRulesTable(t *testing.T) {
	r := testRegistry(t)
	if r.HasBoxRule("kilo") {
		t.Error("kilo has no empty-box recording and must not carry a prompt_box rule")
	}
	for _, suite := range promptBoxRuleSuites {
		t.Run(suite.harness, func(t *testing.T) {
			if !r.HasBoxRule(suite.harness) {
				t.Fatalf("%s has no [prompt_box] rule", suite.harness)
			}
			for _, tc := range suite.cases {
				t.Run(tc.name, func(t *testing.T) {
					screen, shown := splitBoxScreen(tc.rows, tc.faint)
					got := mailTakesScreen(r, suite.harness, screen, shown)
					if got != tc.takes {
						t.Errorf("mailTakes = %v, want %v (ReadMailBox=%+v)", got, tc.takes, r.ReadMailBox(suite.harness, screen, shown, 0))
					}
				})
			}
		})
	}
}

// TestPromptBoxRulesFailWithoutRule is the negative control for every box rule:
// dropping [prompt_box] leaves the empty box unseen and lets draft, menu or
// shell-mode screens pass as ready for mail.
func TestPromptBoxRulesFailWithoutRule(t *testing.T) {
	r := testRegistry(t)
	for _, suite := range promptBoxRuleSuites {
		t.Run(suite.harness, func(t *testing.T) {
			bare := registryWithoutBoxRule(r, suite.harness)
			if bare.HasBoxRule(suite.harness) {
				t.Fatalf("%s still has a box rule in the negative control", suite.harness)
			}
			emptyScreen, emptyShown := splitBoxScreen(suite.cases[0].rows, suite.cases[0].faint)
			if box := bare.ReadMailBox(suite.harness, emptyScreen, emptyShown, 0); box.Known {
				t.Errorf("without a box rule, ReadMailBox still reports Known: %+v", box)
			}
			leaked := 0
			for _, tc := range suite.cases {
				if tc.takes || tc.name == "question" || tc.name == "working" {
					continue
				}
				screen, shown := splitBoxScreen(tc.rows, tc.faint)
				if mailTakesScreen(bare, suite.harness, screen, shown) {
					leaked++
				}
			}
			if leaked == 0 {
				t.Errorf("without a box rule, none of draft/menu/shell leaked mail")
			}
		})
	}
}

// TestPromptBoxTrapEdgeCases checks the command-palette, shell-mode and
// boundary cases across Claude Code, Codex and the measured harnesses.
func TestPromptBoxTrapEdgeCases(t *testing.T) {
	r := testRegistry(t)
	bar := testHalfDn + "\n  ~/x      ctrl+p commands"
	for _, tc := range []struct {
		name    string
		harness string
		rows    string
		faint   string
		takes   bool
	}{
		{
			name:    "claude palette above empty box",
			harness: "claude-code",
			rows:    "  Search commands                                  esc\n" + testRule44 + "\n❯\n" + testRule44 + "\n  ? for shortcuts",
			takes:   false,
		},
		{
			name:    "claude faint shell box without prompt sign",
			harness: "claude-code",
			rows:    testRule44 + "\n! Enter bash command\n" + testRule44 + "\n  ! for bash mode",
			faint:   "! Enter bash command",
			takes:   false,
		},
		{
			name:    "codex plain dot menu below empty box",
			harness: "codex",
			rows:    "• Done.\n› Ask Codex to do anything\n  enter/tab insert · esc close · ↑/↓ select",
			takes:   false,
		},
		{
			name:    "codex shortcuts overlay showing shell mode",
			harness: "codex",
			rows:    "• Done.\n› Ask Codex to do anything\n  ! shell mode             / commands",
			faint:   "Ask Codex to do anything",
			takes:   false,
		},
		{
			name:    "codex shell prompt under faint marker",
			harness: "codex",
			rows:    "› Ask Codex to do anything\n!\n  ? for shortcuts",
			faint:   "Ask Codex to do anything",
			takes:   false,
		},
		{
			name:    "opencode extra blank line in box",
			harness: "opencode",
			rows:    "┃\n┃\n┃\n┃\n┃  Build · Fake\n" + bar,
			takes:   false,
		},
		{
			name:    "opencode rename modal above empty box",
			harness: "opencode",
			rows:    "  Rename session        esc\n\n┃\n┃\n┃\n┃  Build · Fake\n" + bar,
			takes:   false,
		},
		{
			name:    "opencode missing footer",
			harness: "opencode",
			rows:    "┃\n┃\n┃\n┃  Build · Fake\n" + testHalfDn,
			takes:   false,
		},
		{
			name:    "pi scrolled hidden lines",
			harness: "pi",
			rows:    "─── ↑ 2 more ───────\n\n" + testRule44 + "\n~/x\n0.0%/128k (auto)",
			takes:   false,
		},
		{
			name:    "pi missing context footer",
			harness: "pi",
			rows:    testRule44 + "\n\n" + testRule44,
			takes:   false,
		},
		{
			name:    "crush second row typed",
			harness: "crush",
			rows:    "  > Ready!\n ::: now\n :::\n tab focus chat • / or ctrl+p commands",
			takes:   false,
		},
		{
			name:    "crush slash hint gone from footer",
			harness: "crush",
			rows:    "  > Ready!\n :::\n :::\n tab focus chat • ctrl+p commands",
			takes:   false,
		},
		{
			name:    "copilot two blank rows",
			harness: "copilot",
			rows:    testHalfUp + "\n┃\n┃\n" + testHalfDn + "\n Interactive · Manual Approval · / commands · ? help",
			takes:   false,
		},
		{
			name:    "devin welcome placeholder",
			harness: "devin",
			rows:    "  Devin CLI\n❭ Ask Devin to build features, fix bugs, or explain your code",
			takes:   true,
		},
		{
			name:    "qwen framed empty box",
			harness: "qwen",
			rows:    testTopRnd + "\n│ >   Type your message or @path/to/file       │\n" + testBotRnd,
			takes:   true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen, shown := splitBoxScreen(tc.rows, tc.faint)
			if got := mailTakesScreen(r, tc.harness, screen, shown); got != tc.takes {
				t.Errorf("mailTakes = %v, want %v (ReadMailBox=%+v)", got, tc.takes, r.ReadMailBox(tc.harness, screen, shown, 0))
			}
		})
	}
}
