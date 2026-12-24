package harness

import (
	"strings"
	"testing"
)

type boxRuleScreen struct {
	name  string
	rows  string
	faint string
	takes bool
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
	testRule78 = "──────────────────────────────────────────────────────────────────────────────"
	testHalfUp = "╻▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄"
	testHalfDn = "╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀"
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
				rows:  testRule78 + "\n\n" + testRule78 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: true,
			},
			{
				name:  "draft",
				rows:  testRule78 + "\nhello there\n" + testRule78 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: false,
			},
			{
				name:  "menu open",
				rows:  "  Select model\n  → fake [fake] ✓\n  ↑↓ navigate · enter select · esc close\n" + testRule78 + "\n\n" + testRule78 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: false,
			},
			{
				name:  "shell mode",
				rows:  testRule78 + "\n!\n" + testRule78 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake",
				takes: false,
			},
			{
				name:  "question",
				rows:  " Which color?\n → Blue\n   Green\n ↑↓ navigate  enter select  escape/ctrl+c cancel",
				takes: false,
			},
			{
				name:  "working",
				rows:  " now slowly\n ⠧ Working...\n" + testRule78 + "\n\n" + testRule78 + "\n~/x\n↑9 ↓5 0.0%/128k (auto)                                             (fake) fake",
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

// TestPromptBoxRulesTable checks every measured box rule against empty, draft,
// open menu, shell mode, question and working screens. Harnesses without a
// measured empty-box recording must not ship a box rule.
func TestPromptBoxRulesTable(t *testing.T) {
	r := testRegistry(t)
	for _, id := range []string{"kilo", "cline", "gemini-cli", "devin", "kiro", "qwen"} {
		if r.HasBoxRule(id) {
			t.Errorf("%s has no measured empty-box recording and must not carry a prompt_box rule", id)
		}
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

// TestTranscriptReplyNeverCountsAsMenu holds all 11 harnesses with a box rule
// to reply prose mentioning key hints above an empty box.
func TestTranscriptReplyNeverCountsAsMenu(t *testing.T) {
	r := testRegistry(t)
	emptyBoxes := []struct {
		harness string
		rows    string
		faint   string
	}{
		{"claude-code", testRule44 + "\n❯\n" + testRule44 + "\n  ? for shortcuts", ""},
		{"codex", "› Ask Codex to do anything\n  ? for shortcuts                        100% context left", "Ask Codex to do anything"},
		{"antigravity", testRule44 + "\n>\n" + testRule44 + "\n? for shortcuts   auto · Gemini Neon · high", ""},
		{"vibe", testRule44 + "\n>\n" + testRule44, ""},
		{"omp", "╰─", ""},
		{"letta", "›", ""},
		{"maki", "❯\n [BUILD] claude-sonnet · 12k", ""},
		{"opencode", "  ┃\n  ┃\n  ┃\n  ┃  Build · Fake Fake\n  " + testHalfDn + "\n  ~/x                                               14 (0%)  ctrl+p commands", ""},
		{"pi", testRule78 + "\n\n" + testRule78 + "\n~/x\n0.0%/128k (auto)                                                   (fake) fake", ""},
		{"crush", "   > Ready...\n :::\n :::\n  ▼ NORMAL   tab change focus • / or ctrl+p commands • shift+tab mode …", ""},
		{"copilot", " ~/x\n" + testHalfUp + "\n┃\n" + testHalfDn + "\n Interactive · Manual Approval · / commands · ? help · tab next tab", ""},
	}
	replies := []struct {
		name string
		text string
	}{
		{"use esc to close directly above", "  Use Esc to close the editor."},
		{"use esc to close earlier", "  Use Esc to close the editor.\n  Done."},
		{"esc to cancel in reply", "  Use esc to cancel the operation."},
		{"bare esc to cancel in reply", "  esc to cancel"},
		{"arrow keys to navigate in reply", "  Use arrow keys to navigate the file."},
		{"bare arrow keys to navigate in reply", "  arrow keys to navigate"},
		{"press enter and esc prose", "• Press enter to select.\nUse esc to close the editor."},
		{"key binding hint line", "  Key binding       esc"},
	}
	for _, box := range emptyBoxes {
		t.Run(box.harness, func(t *testing.T) {
			if !r.HasBoxRule(box.harness) {
				t.Fatalf("%s has no [prompt_box] rule", box.harness)
			}
			for _, rep := range replies {
				t.Run(rep.name, func(t *testing.T) {
					screen, shown := splitBoxScreen(rep.text+"\n"+box.rows, box.faint)
					got := r.ReadMailBox(box.harness, screen, shown, 0)
					if !got.Known || got.Draft || got.Form {
						t.Errorf("reply %q blocked box reader: ReadMailBox=%+v ReadBox=%+v",
							rep.text, got, r.ReadBox(box.harness, screen, shown, 0))
					}
					tail := screen
					if n := r.ScreenLines(box.harness); n > 0 && len(tail) > n {
						tail = tail[len(tail)-n:]
					}
					if state, _, ok := r.Classify(box.harness, tail); (!ok || state != "working") && !mailTakesScreen(r, box.harness, screen, shown) {
						t.Errorf("reply %q blocked mail (state=%q): ReadMailBox=%+v", rep.text, state, got)
					}
				})
			}
		})
	}
}

// TestPromptBoxTrapEdgeCases checks the command-palette, shell-mode, faint
// placeholder and border-width edge cases across Claude Code, Codex and the
// measured harnesses.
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
			name:    "claude menu above empty box with selected row and footer",
			harness: "claude-code",
			rows:    "  ❯ /model\n    /help\n  ↑/↓ to navigate · enter to select · esc to close\n" + testRule44 + "\n❯\n" + testRule44 + "\n  ? for shortcuts",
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
			name:    "claude shortcuts overlay with bash mode on right",
			harness: "claude-code",
			rows:    testRule44 + "\n❯\n" + testRule44 + "\n  / for commands   ! for bash mode",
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
			name:    "codex shortcuts overlay with shell mode on right",
			harness: "codex",
			rows:    "• Done.\n› Ask Codex to do anything\n  / commands    ! shell mode",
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
			name:    "pi draft ending in short dashes",
			harness: "pi",
			rows:    testRule78 + "\nnotes for the report\n───\n" + testRule78 + "\n~/x\n0.0%/128k (auto)",
			takes:   false,
		},
		{
			name:    "pi scrolled hidden lines",
			harness: "pi",
			rows:    "─── ↑ 2 more ─────────────────────────────────────────────────────────────────\n\n" + testRule78 + "\n~/x\n0.0%/128k (auto)",
			takes:   false,
		},
		{
			name:    "pi missing context footer",
			harness: "pi",
			rows:    testRule78 + "\n\n" + testRule78,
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
			name:    "crush faint Ready for instructions",
			harness: "crush",
			rows:    "   > Ready for instructions\n :::\n :::\n tab focus chat • shift+tab mode • / or ctrl+p commands • ctrl+m models …",
			faint:   "Ready for instructions",
			takes:   true,
		},
		{
			name:    "crush faint Ready...",
			harness: "crush",
			rows:    "   > Ready...\n :::\n :::\n  ▼ NORMAL   tab change focus • / or ctrl+p commands",
			faint:   "Ready...",
			takes:   true,
		},
		{
			name:    "copilot two blank rows",
			harness: "copilot",
			rows:    testHalfUp + "\n┃\n┃\n" + testHalfDn + "\n Interactive · Manual Approval · / commands · ? help",
			takes:   false,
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
