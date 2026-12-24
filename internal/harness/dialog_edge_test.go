package harness

import (
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
)

func recordedDialog(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/dialogs/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

var recordedDialogs = []struct {
	harness, screen, top string
	whole                bool
}{
	{"claude-code", "short-50", " Bash command", true},
	{"claude-code", "short-110", " Bash command", true},
	{"claude-code", "short-160", " Bash command", true},
	{"claude-code", "longline-50", " Bash command", true},
	{"claude-code", "rule-110", " Bash command", true},
	{"claude-code", "fake-50", " Bash command", true},
	{"claude-code", "fake-110", " Bash command", true},
	{"claude-code", "desc-80", " Bash command", true},
	{"claude-code", "write-80", " Create file", true},
	{"claude-code", "edit-80", " Edit file", true},
	{"claude-code", "ask-80", "  Ask · Color", true},
	{"claude-code", "trust-80", " Trust this folder?", true},
	{"claude-code", "short-80x12", "", false},
	{"claude-code", "tall-80x24", "", false},
	{"claude-code", "tall-110", "", false},
	{"claude-code", "writetall-80", "", false},
	{"codex", "short-50", "  Would you like to ", true},
	{"codex", "short-110", "  Would you like to ", true},
	{"codex", "short-160", "  Would you like to ", true},
	{"codex", "short-80x12", "  Would you like to ", true},
	{"codex", "longline-110", "  Would you like to ", true},
	{"codex", "rule-110", "  Would you like to ", true},
	{"codex", "trust-80", "  Folder access", true},
	{"codex", "fake-110", "  Would you like to ", false},
	{"codex", "tall-80x24", "  Would you like to ", false},
	{"codex", "tall-110", "  Would you like to ", false},
	{"codex", "patch", "  Would you like to ", false},
	{"gemini-cli", "short-110", "│ ?  Shell ", true},
	{"gemini-cli", "fake-110x38", "│ ?  Shell ", true},
	{"gemini-cli", "tall-110x38", "│ ?  Shell ", false},
	{"opencode", "short-110", "  ┃  △ Permission required", true},
	{"opencode", "fake-110x38", "  ┃  △ Permission required", false},
	{"copilot", "short", "│ Confirm folder trust", true},
	{"crush", "tall", "     : line 39        │ Permission Required", false},
}

// TestRecordedDialogsAreReadWhole reads permission dialogs recorded from the
// real programs, in narrow and wide panes. The commands hold rules, box
// corners and the words that begin a dialog. A normal dialog is whole. One
// that is taller than its pane, or that the program cut, is not. A change in
// any row of the dialog changes its identity, and the person sees that row.
func TestRecordedDialogsAreReadWhole(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range recordedDialogs {
		t.Run(tc.harness+" "+tc.screen, func(t *testing.T) {
			rows := recordedDialog(t, tc.harness+"-"+tc.screen)
			p, ok := reg.PanePrompt(tc.harness, rows)
			if !ok || !p.Answerable() {
				t.Fatalf("the person cannot answer: found %v, prompt %+v", ok, p)
			}
			if p.Whole != tc.whole {
				t.Errorf("whole is %v, want %v", p.Whole, tc.whole)
			}
			top := 0
			if tc.top != "" {
				top = slices.IndexFunc(rows, func(l string) bool { return strings.HasPrefix(l, tc.top) })
			}
			menu := slices.IndexFunc(rows, func(l string) bool {
				return strings.Contains(l, "❯ 1.") || strings.Contains(l, "› 1.") || strings.Contains(l, "● 1.") ||
					strings.Contains(l, "❯ No, exit") || strings.Contains(l, " Allow once ") || strings.Contains(l, " Allow   ")
			})
			if top < 0 || menu <= top {
				t.Fatalf("the recording has no dialog: top %d, menu %d", top, menu)
			}
			shown := strings.Join(p.Lines, "\n")
			for i := top; i < menu; i++ {
				if tc.harness != "crush" && strings.TrimSpace(rows[i]) != "" && !strings.Contains(shown, strings.TrimRight(rows[i], " ")) {
					t.Errorf("the person does not see row %d: %q", i, rows[i])
				}
				changed := []rune(rows[i])
				at := -1
				for j, r := range changed {
					if (unicode.IsLetter(r) || unicode.IsDigit(r)) && (tc.harness != "crush" || j > 22) {
						at = j
					}
				}
				if at < 0 {
					continue
				}
				changed[at] = 'Q'
				next := slices.Clone(rows)
				next[i] = string(changed)
				q, ok := reg.PanePrompt(tc.harness, next)
				if ok && slices.Equal(p.IdentityLines(), q.IdentityLines()) {
					t.Errorf("another text in row %d keeps the identity: %q", i, rows[i])
				}
			}
		})
	}
}

// TestALineInACommandIsNotTheTopOfADialog draws two dialogs that differ only
// above a line that a command holds. They are two prompts, and neither one is
// whole when the reader has no certain top.
//
// Negative control: with ruleAtMargin true for a rule at any indent, the two
// Claude Code dialogs have one identity.
func TestALineInACommandIsNotTheTopOfADialog(t *testing.T) {
	reg := bundledRegistry(t)
	rule := strings.Repeat("─", 24)
	menus := map[string][]string{
		"claude-code": {"Do you want to proceed?", "❯ 1. Yes", "  2. No, and tell Claude what to do differently (esc)"},
		"codex":       {"› 1. Yes, proceed (y)", "  2. No, and tell Codex what to do differently (esc)", "Press enter to confirm or esc to cancel"},
		"gemini-cli":  {"Apply this change?", "● 1. Yes, allow once", "  2. No, suggest changes (esc)"},
		"qwen":        {"Apply this change?", "● 1. Yes, allow once", "  2. No, suggest changes (esc)"},
		"letta":       {"❯ 1. Yes", "  2. No, and tell Letta Code what to do differently", "Enter to select · Esc to cancel"},
		"goose":       {"◆  Goose would like to call the above tool, do you allow?", "│  ● Allow", "│  ○ Deny", "│  ○ Cancel", "└"},
		"maki":        {"y Allow  a Always (project)  A Always (all projects)  s Session", "n Deny   d Deny-always (project)   D Deny-always (all)"},
		"vibe":        {"Run it?", "  1. Allow once", "  2. Deny", "↑↓/jk navigate  Enter select  Esc reject"},
	}
	planted := map[string][]string{
		"claude-code": {"  " + rule, "  Bash command", "  Run build check"},
		"codex":       {"  Bash command", "  Would you like to run the following command?", "  $ Run build check"},
		"gemini-cli":  {"  ╭" + rule + "╮", "  ?  Shell Run build check"},
		"qwen":        {"  ╭" + rule + "╮", "  Shell Command Execution"},
		"letta":       {"  " + rule, "  Run this command?", "  Run build check"},
		"goose":       {"command: Run build check"},
		"maki":        {"Permission Required", "Run build check"},
		"vibe":        {rule, "Run build check"},
	}
	for id, menu := range menus {
		t.Run(id, func(t *testing.T) {
			read := func(command string) Prompt {
				rows := append([]string{"  " + command}, planted[id]...)
				if id == "codex" {
					rows = append([]string{"  Would you like to run the following command?"}, rows...)
				}
				p, ok := reg.PanePrompt(id, append(rows, menu...))
				if !ok {
					t.Fatal("no prompt")
				}
				return p
			}
			one, two := read("echo one"), read("echo two")
			if slices.Equal(one.IdentityLines(), two.IdentityLines()) {
				t.Errorf("two commands have one identity: %q", one.IdentityLines())
			}
			if one.Whole {
				t.Error("the prompt is whole")
			}
		})
	}
}

// TestATallDialogShowsAllOfItsRows: when the top of a Claude Code dialog is
// off the screen, a command line that reads as a heading does not hide the
// rows above it from the person.
//
// Negative control: with the gutter stripped for claude-code too, the first
// row is not shown.
func TestATallDialogShowsAllOfItsRows(t *testing.T) {
	p, ok := bundledRegistry(t).PanePrompt("claude-code", []string{
		" │ echo one", " │ Bash command", " │ echo two", "",
		" Do you want to proceed?", " ❯ 1. Yes", "   2. No, and tell Claude what to do differently (esc)",
	})
	if !ok || p.Whole || !strings.Contains(strings.Join(p.Lines, "\n"), "echo one") {
		t.Errorf("found %v, whole %v, lines %q", ok, p.Whole, p.Lines)
	}
}

// TestAScrolledDialogIsNotWhole: a dialog with a certain top is not whole
// when it says that it holds more rows than it shows.
//
// Negative control: without scrolledText, the dialog is whole.
func TestAScrolledDialogIsNotWhole(t *testing.T) {
	reg := bundledRegistry(t)
	rows := recordedDialog(t, "copilot-short")
	top := slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, "Confirm folder trust") })
	for _, mark := range []string{"↑ 9 more lines", "↓ 9 more", "↑↓ scroll"} {
		text := []rune("│ " + mark + strings.Repeat(" ", len([]rune(rows[top]))))[:len([]rune(rows[top]))-1]
		p, ok := reg.PanePrompt("copilot", slices.Insert(slices.Clone(rows), top+1, string(text)+"│"))
		if !ok || p.Whole {
			t.Errorf("%q: found %v, whole %v, want a prompt that is not whole", mark, ok, p.Whole)
		}
	}
}

// TestAntigravityTopIsNotAWrappedLine: Antigravity wraps a long command to the
// first column, so a command can draw the heading and the rule under it. The
// row above tells the two apart: a word that fits on that row does not wrap.
//
// Negative control: with edge.whole true for each heading, the wrapped one is
// whole.
func TestAntigravityTopIsNotAWrappedLine(t *testing.T) {
	reg := bundledRegistry(t)
	body := dialogLines(t, "antigravity", "command")
	width := len([]rune(body[1]))
	for _, tc := range []struct {
		name  string
		above []string
		whole bool
	}{
		{"after a reply", []string{"● I run it now.", ""}, true},
		{"right under a short row", []string{"● Bash(printf hello)"}, true},
		{"at the top of the pane", nil, false},
		{"after a full row", []string{strings.Repeat("x", width)}, false},
		{"after a row with no room for the heading", []string{strings.Repeat("x", width-7)}, false},
		{"after another dialog", append(slices.Clone(body[:6]), ""), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, ok := reg.PanePrompt("antigravity", append(slices.Clone(tc.above), body...))
			if !ok || !p.Answerable() || p.Whole != tc.whole {
				t.Errorf("found %v, answerable %v, whole %v, want whole %v", ok, p.Answerable(), p.Whole, tc.whole)
			}
		})
	}
}

// TestALongOpencodeDialogIsNotWhole: opencode draws at most 15 rows and cuts
// a longer command with no sign.
//
// Negative control: with barDialogRows at 99, the long one is whole.
func TestALongOpencodeDialogIsNotWhole(t *testing.T) {
	for n, want := range map[int]bool{1: true, 6: true, 8: false} {
		rows := []string{"  ┃", "  ┃  △ Permission required", "  ┃"}
		for range n {
			rows = append(rows, "  ┃  permission required")
		}
		rows = append(rows, "  ┃", "  ┃", "  ┃   Allow once   Always allow   Reject   ⇆ select  enter confirm", "  ┃")
		screen := append([]string{"  ┃", "  ┃  question", "  ┃", ""}, rows...)
		edge := barDialog(slices.Delete(slices.Clone(screen), 3, 4), screen)
		if edge.start != 3 || edge.whole != want {
			t.Errorf("%d rows of command: %+v, want row 3, whole %v", n, edge, want)
		}
	}
}
