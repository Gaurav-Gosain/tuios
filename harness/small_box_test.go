package harness

import (
	"strings"
	"testing"
)

type smallScreen struct {
	name    string
	harness string
	rows    string
	faint   string
	want    Box
	state   string
}

func (s smallScreen) read(r *Registry) (tail, shown []string, below int) {
	rows := strings.Split(s.rows, "\n")
	for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
		rows = rows[:len(rows)-1]
		below++
	}
	tail = fixtureTail(rows, r.ScreenLines(s.harness))
	for _, line := range tail {
		if s.faint != "" {
			line = strings.ReplaceAll(line, s.faint, strings.Repeat(" ", len([]rune(s.faint))))
		}
		shown = append(shown, strings.TrimRight(line, " "))
	}
	return tail, shown, below
}

const (
	claudeRule  = "───────────────────────────────────────────"
	claudeAbove = "  ✉ You've got mail · a letter from the\n  Claude Code team ·\n  /letter to open       /snow to turn off\n          0 tokens · current: 2.1.357 · …\n"
	formTail    = "    2. Not now\n    3. Don't show again\n  Enter to confirm · Esc to cancel\n"
)

var (
	boxEmpty    = Box{Known: true}
	boxCutEmpty = Box{Known: true, Cut: true}
	boxCutDraft = Box{Known: true, Draft: true, Cut: true}
	boxCutBlind = Box{Cut: true}
	boxDraft    = Box{Known: true, Draft: true}
)

var smallScreens = []smallScreen{
	{"live 43x8, empty", "claude-code", "\n" + claudeAbove[strings.Index(claudeAbove, "  Claude"):] + claudeRule + "\n❯\n" + claudeRule, "", boxEmpty, "idle"},
	{"live 43x6, empty", "claude-code", claudeAbove + claudeRule + "\n❯", "", boxCutEmpty, "none"},
	{"live 43x6, typed", "claude-code", claudeAbove + claudeRule + "\n❯ hello there", "", boxCutDraft, "none"},
	{"live 43x8, two rows typed", "claude-code", "\n" + claudeAbove + claudeRule + "\n❯ hello there\n  second", "", boxCutDraft, "none"},
	{"live 43x8, second row typed", "claude-code", "\n" + claudeAbove + claudeRule + "\n❯\n  hidden", "", boxCutDraft, "none"},
	{"43x8, a blank second row", "claude-code", "\n" + claudeAbove + claudeRule + "\n❯\n", "", boxCutBlind, "none"},
	{"live 43x5, only the top line", "claude-code", claudeAbove + claudeRule, "", Box{}, "none"},
	{"live 43x6, slash menu", "claude-code", "\n  ❯ /hyperframes     Read first to make,\n                     edit, animate or re…\n    …flow-authoring  Load the reference\n                     for writing Workflo…\n❯ /", "", Box{}, "none"},
	{"43x6, faint suggestion", "claude-code", claudeAbove + claudeRule + "\n❯ Try \"fix lint errors\"", "Try \"fix lint errors\"", boxCutEmpty, "none"},
	{"43x6, a rule in the answer above", "claude-code", "Done.\n" + claudeRule + "\n❯ is the prompt sign.\n\n" + claudeRule + "\n❯", "", boxCutEmpty, "none"},
	{"43x6, working", "claude-code", "\n✻ Thinking… (12s · ↑ 1.2k tokens)\n\n\n" + claudeRule + "\n❯", "", boxCutEmpty, "working"},
	{"43x6, background agents", "claude-code", "\n\n✻ Waiting for 2 background agents to finish\n\n" + claudeRule + "\n❯", "", boxCutEmpty, "working"},
	{"43x6, usage limit", "claude-code", "\n\n ⎿  You've hit your session limit\n\n" + claudeRule + "\n❯", "", boxCutEmpty, "limit_reached"},
	{"43x8, permission dialog", "claude-code", " Bash command\n   rm -rf build\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend", "", Box{Form: true}, "needs_input"},
	{"43x6, permission dialog with its end cut off", "claude-code", claudeRule + "\n Bash command\n   rm -rf build\n\n Do you want to proceed?\n ❯ 1. Yes", "", Box{Form: true}, "needs_input"},
	{"43x6, the cursor on an option under a rule", "claude-code", "  2. Blue\n     A calm color\n  3. Type something.\n\n" + claudeRule + "\n❯ 4. Chat about this", "", Box{}, "none"},
	{"43x8, form over a cut box", "claude-code", "  Teach auto mode?\n  ❯ 1. Yes\n" + formTail + "\n" + claudeRule + "\n❯", "", Box{Form: true}, "needs_input"},
	{"43x6, a question over a cut box", "claude-code", " Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n" + claudeRule + "\n❯", "", Box{Form: true}, "needs_input"},
	{"43x6, form with its question cut off", "claude-code", formTail + "\n" + claudeRule + "\n❯", "", Box{}, "none"},
	{"43x7, form with its question cut off over a whole box", "claude-code", formTail + "\n" + claudeRule + "\n❯\n" + claudeRule, "", Box{}, "idle"},
	{"43x6, form with a wrapped footer", "claude-code", "    2. Blue\n  Enter to select · ↑/↓ to navigate · Esc\n  to cancel\n\n" + claudeRule + "\n❯", "", Box{}, "none"},
	{"43x6, multi-select form cut off above cut box", "claude-code", "    2. [ ] Green\n    3. [ ] Red\n  ↑/↓ to navigate · space to toggle · esc to cancel\n" + claudeRule + "\n❯", "", Box{}, "none"},
	{"43x7, multi-select form cut off above whole box", "claude-code", "    2. [ ] Green\n    3. [ ] Red\n  ↑/↓ to navigate · space to toggle · esc to cancel\n" + claudeRule + "\n❯\n" + claudeRule, "", Box{}, "idle"},
	{"43x6, add-folder footer cut off above cut box", "claude-code", "  ❯ No, start without it\n    Yes, add it\n  enter to confirm · esc to exit\n" + claudeRule + "\n❯", "", Box{}, "none"},
	{"43x7, mcp footer cut off above whole box", "claude-code", "    Accept  ❯ Decline\n  ↑/↓ to navigate · esc to cancel\n" + claudeRule + "\n❯\n" + claudeRule, "", Box{}, "idle"},
	{"43x6, options scrolled above cut box", "claude-code", "  ❯ 1. Yes\n    2. Yes, allow all edits\n    3. No\n" + claudeRule + "\n❯", "", Box{}, "none"},
	{"43x7, options scrolled above whole box", "claude-code", "  ❯ 1. Yes\n    2. Yes, allow all edits\n    3. No\n" + claudeRule + "\n❯\n" + claudeRule, "", Box{}, "idle"},
	{"30x6, wrapped enter-to-submit footer below box", "claude-code", "──────────────────────────────\n❯\n──────────────────────────────\nenter to submit ·\nesc to cancel", "", Box{Form: true}, "needs_input"},

	{"live 65x8, moving dots", "codex", "     ~/project\n  Local  ⌃x b cycle\n\n                                  ⢀     ⠁                 ⠂\n› Ask Codex to do anything⡀                                  ⠈\n      ⠠⢀            ⠠     ⠄         ⠠        ⢀ ⢀     ⡀\n  GPT-6.3-Astra low · ~/project\n  ← for agents · ? for shortcuts        ⚠ 1 warning · f2 to view", "Ask Codex to do anything", boxEmpty, "idle"},
	{"live 43x8, a dot after the sign", "codex", "     ~/project\n  Local  ⌃x b cycle\n\n⠁   ⠈         ⠄             ⠈   ⠁ ⢀\n›⠁Ask Codex to do anything⡀        ⠈ ⠂  ⠁ ⠁\n                 ⠄  ⠠\n  GPT-6.3-Astra low · ~/project\n  ← for agents    ⚠ 1 warning · f2 to view", "Ask Codex to do anything", boxEmpty, "none"},
	{"live 43x6, at rest", "codex", "\n\n› Ask Codex to do anything\n\n  GPT-6.3-Astra low · ~/project\n  ← for agents    ⚠ 1 warning · f2 to view", "Ask Codex to do anything", boxEmpty, "none"},
	{"live 43x6, typed", "codex", "\n\n› hello\n\n  GPT-6.3-Astra low · ~/project\n                  ⚠ 1 warning · f2 to view", "", boxDraft, "none"},
	{"live 43x5, two rows typed", "codex", "\n› hello\n  second\n\n                  ⚠ 1 warning · f2 to view", "", boxDraft, "none"},
	{"live 43x3, two rows typed", "codex", "\n› second                                  ↑\n", "↑", boxDraft, "none"},
	{"43x4, scrolled blank row with faint arrow", "codex", "\n›                                         ↑\n", "↑", boxDraft, "none"},
	{"43x4, blank first row, typed second row, no footer", "codex", "\n›\n  delete production", "", boxDraft, "none"},
	{"43x6, blank first row, typed second row, one footer", "codex", "\n›\n  delete production\n  ← for agents · ? for shortcuts", "", boxDraft, "idle"},
	{"43x6, only dots typed", "codex", "\n\n› ⠋\n\n  GPT-6.3-Astra low · ~/project\n                  ⚠ 1 warning · f2 to view", "", boxDraft, "none"},
	{"live 43x6, hooks prompt", "codex", "\n  [… 4 lines]\n› 1. Review hooks\n  2. Trust all and continue\n  3. Continue without trusting (hooks won't\n  enter confirm · esc skip", "", boxDraft, "none"},

	{"live 43x6, the hint is cut", "antigravity", " ┃ for efficient, fast tasks.\n ┃ esc to dismiss\n" + claudeRule + "\n> Auto mode: edits & safe commands auto...\n" + claudeRule + "\n? for shortcuts   auto · Gemini Neon · high", "", boxEmpty, "idle"},
	{"live 41x6, the hint is cut", "antigravity", " ┃ for efficient, fast tasks.\n ┃ esc to dismiss\n─────────────────────────────────────────\n> Auto mode: edits & safe commands au...\n─────────────────────────────────────────\n? for shortcuts", "", boxEmpty, "idle"},
	{"43x6, after a turn", "antigravity", "> Reply OK only.\n  OK\n" + claudeRule + "\n>\n" + claudeRule + "\n? for shortcuts   auto · Gemini Neon · high", "", boxEmpty, "idle"},
	{"43x6, typed", "antigravity", "  OK\n\n" + claudeRule + "\n> Auto mode: is it on...\n" + claudeRule + "\n? for shortcuts   auto · Gemini Neon · high", "", boxDraft, "idle"},
	{"30x6, wrapped write-in footer", "antigravity", "──────────────────────────────\n>\n──────────────────────────────\nenter Submit ·\nesc Back\nauto · Gemini Neon · high", "", Box{Form: true}, "needs_input"},
	{"43x6, empty box over enter Submit", "antigravity", "  Your answer:\n" + claudeRule + "\n>\n" + claudeRule + "\n  enter Submit", "", Box{}, "none"},
}

// TestSmallPaneBox reads the input box and the state from the screens of small
// panes. Claude Code draws its box below the end of a pane of 7 rows or less.
// Codex and Antigravity keep the whole box on the screen.
//
// Each case is a whole screen. The ones marked live are from Claude Code
// 2.1.357, codex-cli 0.179.0 and Antigravity CLI 1.6.1 in a detached tuios pane
// of that size. The others are put together from the live ones and the fixtures
// of the large panes.
//
// Negative control: with cutPromptBox always false, the live 43x6 screen has no
// box, and a rule in the answer above it is taken for the top of the box.
func TestSmallPaneBox(t *testing.T) {
	r := testRegistry(t)
	for _, s := range smallScreens {
		t.Run(s.harness+" "+s.name, func(t *testing.T) {
			tail, shown, below := s.read(r)
			if got := r.ReadBox(s.harness, tail, shown, below); got != s.want {
				t.Errorf("the box reads %+v, want %+v\n%s", got, s.want, s.rows)
			}
			state, _, ok := r.Classify(s.harness, tail)
			if !ok {
				state = "none"
			}
			if state != s.state {
				t.Errorf("classified as %s, want %s\n%s", state, s.state, s.rows)
			}
		})
	}
}

// TestCutBoxNeedsTheEndOfTheScreen: the bottom of a box is cut off only by the
// end of the screen. A caller that does not know where the screen ends gets no
// empty box, and BoxDraft is such a caller.
func TestCutBoxNeedsTheEndOfTheScreen(t *testing.T) {
	r := testRegistry(t)
	tail := []string{claudeRule, "❯"}
	for below, known := range map[int]bool{-1: false, 0: true, 1: false} {
		if got := r.ReadBox("claude-code", tail, nil, below); got != (Box{Known: known, Cut: true}) {
			t.Errorf("%d blank rows below: %+v, want known %v", below, got, known)
		}
	}
	if draft, known := r.BoxDraft("claude-code", tail, nil); draft || known {
		t.Errorf("BoxDraft says draft %v known %v, want neither", draft, known)
	}
}

// TestACutModeHintIsNoDraft holds the box of Antigravity to the hint rows that
// version 1.6.1 draws in panes of 12 to 80 columns. Text that a person typed is
// a draft, also when it starts like a hint or ends with three dots.
//
// Negative control: with hintSign always false, each cut hint is a draft.
func TestACutModeHintIsNoDraft(t *testing.T) {
	r := testRegistry(t)
	for _, tc := range []struct {
		width int
		row   string
		draft bool
	}{
		{80, "> Auto mode: edits & safe commands auto-approved (shift+tab to cycle)", false},
		{69, "> Auto mode: edits & safe commands auto-approved (shift+tab to cy...", false},
		{60, "> Auto mode: edits & safe commands auto-approved (shift+...", false},
		{54, "> Auto mode: edits & safe commands auto-approved (...", false},
		{46, "> Auto mode: edits & safe commands auto-ap...", false},
		{30, "> Auto mode: edits & safe ...", false},
		{24, "> Auto mode: edits &...", false},
		{12, "> Auto m...", false},
		{46, "> Plan mode: research & plan only (shift+t...", false},
		{60, "> Accept-edits mode: file edits auto-approved (shift+tab...", false},
		{46, "> Accept-edits mode: file edits auto-appro...", false},
		{46, "> Auto mode: edits...", true},
		{46, "> Plan...", true},
		{46, "> Auto mode: edits & unsafe commands auto-...", true},
		{46, "> Auto mode: edits & safe commands auto-app", true},
		{46, "> ...", true},
	} {
		rule := strings.Repeat("─", tc.width)
		tail := []string{"  OK", rule, tc.row, rule, "? for shortcuts"}
		if got := r.ReadBox("antigravity", tail, nil, 0); !got.Known || got.Draft != tc.draft {
			t.Errorf("%d columns, %q: %+v, want draft %v", tc.width, tc.row, got, tc.draft)
		}
	}
	rule := strings.Repeat("─", 46)
	tail := []string{rule, "> Auto mode: edits & safe commands auto-ap...", "  and more", rule, "? for shortcuts"}
	if got := r.ReadBox("antigravity", tail, nil, 0); !got.Draft {
		t.Errorf("a second row with text: %+v, want a draft", got)
	}
}

// TestDraftsNeverReadEmptyAcrossPaneSizes holds Claude Code, Codex and
// Antigravity to typed text across panes of 4 to 12 rows and 30 to 200 columns.
//
// Negative control: before tightening codex.toml and showsPlaceholder, a Codex
// blank first row with text on the second row and a scrolled row ending in a
// faint ↑ both read as empty boxes.
func TestDraftsNeverReadEmptyAcrossPaneSizes(t *testing.T) {
	r := testRegistry(t)
	for _, w := range []int{30, 43, 60, 80, 120, 200} {
		rule := strings.Repeat("─", w)
		for _, h := range []int{4, 5, 6, 7, 8, 10, 12} {
			claude := []string{"  header", rule, "❯ delete production"}
			if h >= 8 {
				claude = append(claude, rule, "  ? for shortcuts")
			}
			if got := r.ReadBox("claude-code", claude, claude, 0); !got.Draft {
				t.Errorf("claude-code %dx%d typed: %+v, want draft", w, h, got)
			}

			for _, rows := range [][]string{
				{"›", "  delete production"},
				{"›", "  delete production", "  ← for agents · ? for shortcuts"},
			} {
				if got := r.ReadBox("codex", rows, rows, 0); !got.Draft {
					t.Errorf("codex %dx%d second-line draft %q: %+v, want draft", w, h, rows, got)
				}
			}
			scrolled := []string{"›" + strings.Repeat(" ", w-2) + "↑"}
			scrolledShown := []string{"›"}
			if got := r.ReadBox("codex", scrolled, scrolledShown, 0); !got.Draft {
				t.Errorf("codex %dx%d scrolled blank row with faint ↑: %+v, want draft", w, h, got)
			}

			for _, rows := range [][]string{
				{"  OK", rule, "> delete production", rule, "? for shortcuts"},
				{"  OK", rule, ">", "  delete production", rule, "? for shortcuts"},
			} {
				if got := r.ReadBox("antigravity", rows, rows, 0); !got.Draft {
					t.Errorf("antigravity %dx%d draft %q: %+v, want draft", w, h, rows, got)
				}
			}
		}
	}
}

func TestMenuAboveEmptyBox(t *testing.T) {
	r := testRegistry(t)
	for _, menu := range []string{
		"❯ 1. Keep\n  2. Drop\n⏺ Note: applies to draft.go",
		"❯ 1. Full\n2. Fast\n3. Lint\n4. Bench\n5. Skip",
		"❯ 1. Yes\n  command\n2. Allow all\n  similar commands\n3. No\n  tell Claude",
		"❯ 1. Yes\n2. No\nEnter to confirm ·\nEsc to can\ncel",
		"❯ 3. No\n   tell Claude",
		"Allow this change?\n  ❯ 1. Keep\n  2. Drop",
		"Enter to confirm ·\nEsc to can\ncel",
	} {
		for _, box := range [][]string{{claudeRule, "❯"}, {claudeRule, "❯", claudeRule}} {
			tail := append(strings.Split(menu, "\n"), box...)
			if got := r.ReadBox("claude-code", tail, nil, 0); got.Known {
				t.Errorf("menu %q above %q read as %+v", menu, box, got)
			}
		}
	}
}

func TestMailChecksFormsBeyondTheInputRegion(t *testing.T) {
	r := testRegistry(t)
	for id, box := range map[string][]string{
		"codex":       {"› Ask Codex to do anything", "  ? for shortcuts"},
		"antigravity": {claudeRule, ">", claudeRule, "? for shortcuts"},
	} {
		if got := r.ReadMailBox(id, box, nil, 0); !got.Known || got.Draft {
			t.Errorf("%s: ordinary hint held the mail: %+v", id, got)
		}
		for _, line := range []string{"  ❯ 1. Select this option", "  ❯ 2. Keep the change"} {
			tail := []string{line}
			for range r.ScreenLines(id) {
				tail = append(tail, "  wrapped text")
			}
			tail = append(tail, box...)
			if got := r.ReadMailBox(id, tail, nil, 0); got.Known {
				t.Errorf("%s: %q still accepts mail: %+v", id, line, got)
			}
		}
	}
}

func TestReplyAboveAnEmptyBox(t *testing.T) {
	r := testRegistry(t)
	boxes := map[string]int{"claude-code-idle.txt": 4, "codex-0.179.0.txt#2": 3, "antigravity-1.6.2.txt#4": 4}
	for _, fx := range loadScreenFixtures(t) {
		n, ok := boxes[fx.file]
		if !ok {
			continue
		}
		delete(boxes, fx.file)
		id, box := fx.harness, fixtureTail(fx.screen, n)
		for _, reply := range []string{
			"Which change should I make?",
			"  1. Run the checks\n  2. Check the log",
			"│ Result │ Ready? │",
			"  return ok ? 1 : 0",
			"   3. No\n   tell Claude",
			"Allow this change?\n  Keep\n  Drop",
		} {
			tail := append(strings.Split(reply, "\n"), box...)
			if got := r.ReadMailBox(id, tail, nil, 0); !got.Known || got.Draft {
				t.Errorf("%s held mail after %q: %+v", id, reply, got)
			}
		}
	}
	if len(boxes) != 0 {
		t.Fatalf("missing idle screens: %v", boxes)
	}
}

// TestMailReadsPastPrompts: a prompt that the agent already took stays on the
// screen above the box. It is no draft and no menu, and neither is a reply that
// names a key.
func TestMailReadsPastPrompts(t *testing.T) {
	r := testRegistry(t)
	claude := "\n" + claudeRule + "\n❯\n" + claudeRule + "\n  ? for shortcuts"
	codex := "\n› Ask Codex to do anything\n  GPT-6.3-Astra low · ~/project\n  ← for agents · ? for shortcuts"
	for _, tc := range []struct {
		name, harness, rows string
		sent                []string
		empty               bool
	}{
		{"Codex prompt", "codex", "› Reply OK only.\n• OK" + codex, nil, true},
		{"Codex numbered prompt", "codex", "› 1. Fix the login test\n  2. Update the docs\n• Done." + codex, []string{"1. Fix the login test"}, true},
		{"Claude numbered prompt", "claude-code", "❯ 1. Fix the login test\n  2. Update the docs\n⏺ Done." + claude, []string{"1. Fix the login test"}, true},
		{"wrapped prompt", "claude-code", "❯ 1. Fix the login\n  test and the docs\n⏺ Done." + claude, []string{"1. Fix the login test and the docs"}, true},
		{"reply about a key", "claude-code", "⏺ The dialog now shows Esc to cancel.\n  I also moved enter to confirm." + claude, nil, true},
		{"menu nobody sent", "claude-code", "❯ 1. Fix the login test\n  2. Update the docs" + claude, nil, false},
		{"menu in a column", "claude-code", "  ❯ 1. Fix the login test\n    2. Skip it" + claude, []string{"1. Fix the login test"}, false},
		{"short choice", "claude-code", "❯ 1. Yes\n  2. No" + claude, []string{"1. Yes"}, false},
		{"footer in a narrow pane", "claude-code", "Which one?\n  Keep\n  Drop\n  ↑/↓ to navigate ·\n  enter to select · es\n  c to cancel" + claude, nil, false},
		{"footer with its start cut off", "claude-code", "navigate · enter to select · esc to cancel" + claude, nil, false},
		{"Codex footer", "codex", "Allow it?\n  Press enter to confirm or esc to cancel" + codex, nil, false},
	} {
		tail := strings.Split(tc.rows, "\n")
		var shown []string
		for _, row := range tail {
			shown = append(shown, strings.TrimRight(strings.ReplaceAll(row, "Ask Codex to do anything", ""), " "))
		}
		if got := r.ReadMailBox(tc.harness, tail, shown, 1, tc.sent...); (got.Known && !got.Draft) != tc.empty {
			t.Errorf("%s: %+v, want empty %v", tc.name, got, tc.empty)
		}
	}
	draft := []string{"› Reply OK only.", "• OK", "› delete", "  the branch", "  ? for shortcuts"}
	if got := r.ReadMailBox("codex", draft, draft, 0, "delete the branch"); !got.Draft {
		t.Errorf("a draft under a past prompt: %+v", got)
	}
}

func TestRecordedFootersStartAHint(t *testing.T) {
	seen := 0
	for _, fx := range loadScreenFixtures(t) {
		if fx.harness != "claude-code" && fx.harness != "codex" && fx.harness != "antigravity" {
			continue
		}
		for _, row := range fx.screen {
			if strings.Contains(row, "•") || strings.Contains(row, "⏵⏵") || !formFooter().MatchString(row) {
				continue
			}
			seen++
			if tail := []string{"a", "b", row, claudeRule, "❯", claudeRule}; !formAbove(tail, 3, nil) {
				t.Errorf("%s: footer %q is not seen", fx.file, row)
			}
		}
	}
	if seen < 10 {
		t.Fatalf("only %d recorded footers", seen)
	}
}

func TestQueuedMessageHint(t *testing.T) {
	r := testRegistry(t)
	rule := strings.Repeat("─", 80)
	const hint = "Press up to edit queued messages"
	for _, tc := range []struct {
		text  string
		draft bool
	}{
		{"❯\u00a0" + hint, false},
		{"❯ " + hint, false},
		{"❯\u00a0P", true},
		{"❯\u00a0" + hint + " later", true},
		{"❯\u00a0Press up to edit", true},
		{"❯\u00a0" + hint + "\n  second line", true},
	} {
		rows := append([]string{rule}, strings.Split(tc.text, "\n")...)
		rows = append(rows, rule, "  esc to interrupt")
		if b := r.ReadMailBox("claude-code", rows, rows, 0); !b.Known || b.Draft != tc.draft {
			t.Errorf("%q: box %+v, want draft %v", tc.text, b, tc.draft)
		}
	}
}
