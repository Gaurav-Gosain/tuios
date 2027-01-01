package harness

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

var claudeApproval = []string{
	"────────────────────────────────────────",
	" Bash command",
	"   rm -rf build",
	" Do you want to proceed?",
	" ❯ 1. Yes",
	"   2. Yes, and don't ask again for rm commands in /src/app",
	"   3. No, and tell Claude what to do differently (esc)",
}

func bundledRegistry(t *testing.T) *Registry {
	t.Helper()
	reg, errs := Load()
	if len(errs) != 0 {
		t.Fatalf("loading the bundled manifests: %v", errs)
	}
	return reg
}

func screenPrompt(t *testing.T, reg *Registry, id string, tail []string) Prompt {
	t.Helper()
	p, ok := reg.ScreenPrompt(id, tail, tail)
	if !ok {
		t.Fatalf("no prompt read on %q", tail)
	}
	return p
}

func sent(t *testing.T, p Prompt, action, value string) string {
	t.Helper()
	r, err := p.Resolve(action, value)
	if err != nil {
		t.Fatalf("%s %q: %v", action, value, err)
	}
	if r.Text != "" {
		return "text:" + r.Text
	}
	return fmt.Sprintf("%q", string(r.Move)+string(r.Keys))
}

// TestClaudeApprovalIsAnsweredByItsOwnKeys holds the bundled claude-code rule
// to the keys its menu takes: the digit of the option, and esc for no.
func TestClaudeApprovalIsAnsweredByItsOwnKeys(t *testing.T) {
	reg := bundledRegistry(t)
	p := screenPrompt(t, reg, "claude-code", claudeApproval)
	if p.Kind != PromptKindApproval || p.Source != PromptSourceScreen {
		t.Errorf("kind %q source %q", p.Kind, p.Source)
	}
	if len(p.Options) != 3 || p.Options[0].Label != "Yes" || p.Options[2].N != 3 {
		t.Fatalf("options %+v", p.Options)
	}
	if got := strings.Join(p.Actions(), ","); got != "approve,approve_always,deny,choose" {
		t.Errorf("actions %s", got)
	}
	for _, c := range []struct{ action, value, want string }{
		{ActionApprove, "", `"1"`},
		{ActionApproveAlways, "", `"2"`},
		{ActionDeny, "", `"\x1b"`},
		{ActionChoose, "3", `"3"`},
	} {
		if got := sent(t, p, c.action, c.value); got != c.want {
			t.Errorf("%s %s sends %s, want %s", c.action, c.value, got, c.want)
		}
	}
	for _, c := range []struct{ action, value string }{
		{ActionChoose, "4"},
		{ActionChoose, "one"},
		{ActionText, "use main"},
		{"shrug", ""},
	} {
		if _, err := p.Resolve(c.action, c.value); err == nil {
			t.Errorf("%s %q resolved on a menu that does not offer it", c.action, c.value)
		}
	}
}

// TestApproveAlwaysNeedsItsLabel is why an answer names a label and not only a
// key: on a menu with only Yes and No, 2 is No, so approve_always must not be
// offered at all.
func TestApproveAlwaysNeedsItsLabel(t *testing.T) {
	reg := bundledRegistry(t)
	p := screenPrompt(t, reg, "claude-code", []string{
		" Do you want to make this edit to main.go?",
		" ❯ 1. Yes",
		"   2. No, and tell Claude what to do differently (esc)",
	})
	if slices.Contains(p.Actions(), ActionApproveAlways) {
		t.Fatalf("approve_always offered on a Yes/No menu: %v", p.Actions())
	}
	if _, err := p.Resolve(ActionApproveAlways, ""); err == nil {
		t.Fatal("approve_always resolved on a menu whose option 2 is No")
	}
	if got := sent(t, p, ActionApprove, ""); got != `"1"` {
		t.Errorf("approve sends %s", got)
	}
}

// TestCodexApprovalPressesItsPrintedShortcuts: Codex prints each option's key,
// and the rule presses it once the label is there.
func TestCodexApprovalPressesItsPrintedShortcuts(t *testing.T) {
	reg := bundledRegistry(t)
	tail := []string{
		"Would you like to run the following command?",
		"$ go test ./...",
		"› 1. Yes, proceed (y)",
		"  2. Yes, and don't ask again for this command (a)",
		"  3. No, and tell Codex what to do differently (esc)",
		"Press enter to confirm or esc to cancel",
	}
	p := screenPrompt(t, reg, "codex", tail)
	if got := strings.Join(p.Lines, "\n"); !strings.Contains(got, "$ go test ./...") || !strings.HasSuffix(got, "esc to cancel") {
		t.Errorf("the prompt's lines are %q", got)
	}
	for _, c := range []struct{ action, want string }{
		{ActionApprove, `"y"`}, {ActionApproveAlways, `"a"`}, {ActionDeny, `"\x1b"`},
	} {
		if got := sent(t, p, c.action, ""); got != c.want {
			t.Errorf("%s sends %s, want %s", c.action, got, c.want)
		}
	}
	q := screenPrompt(t, reg, "codex", []string{
		"Which database should the service use?",
		"› 1. Postgres",
		"  2. SQLite",
		"Press enter to confirm or esc to cancel",
	})
	if got := strings.Join(q.Actions(), ","); got != "deny" {
		t.Errorf("a question form offers %s, want deny", got)
	}
}

// TestNoPromptNoAnswer: a screen no needs_input rule reads is not a prompt,
// and a rule that declares no answers answers nothing.
func TestNoPromptNoAnswer(t *testing.T) {
	reg := bundledRegistry(t)
	if _, ok := reg.ScreenPrompt("claude-code", []string{"────", "❯", "────"}, nil); ok {
		t.Error("an idle prompt box read as a prompt")
	}
	r := mustManifest(t, `
[screen]
enabled = true
[[screen.rule]]
state = "needs_input"
all = ["Proceed?"]
`)
	p, ok := r.ScreenPrompt("x-agent", []string{"Proceed?", "1. Yes"}, []string{"Proceed?", "1. Yes"})
	if !ok {
		t.Fatal("the rule did not read its prompt")
	}
	if p.Answerable() || len(p.Actions()) != 0 {
		t.Errorf("a rule with no answers offers %v", p.Actions())
	}
	if _, err := p.Resolve(ActionChoose, "1"); err == nil {
		t.Error("a rule with no answers resolved a choice")
	}
}

// TestTitleAnswersPressKeys: a title rule can answer with keys, and only keys,
// since a title shows no options.
func TestTitleAnswersPressKeys(t *testing.T) {
	r := mustManifest(t, `
[title]
enabled = true
[[title.rule]]
state = "needs_input"
any = ["Action Required"]
[title.rule.answers]
approve = { keys = ["y"] }
deny = { keys = ["n", "enter"] }
text = true
`)
	p, ok := r.TitlePrompt("x-agent", "Action Required - x")
	if !ok {
		t.Fatal("the title rule did not read the title")
	}
	if p.Source != PromptSourceTitle || p.Lines[0] != "Action Required - x" {
		t.Errorf("prompt %+v", p)
	}
	if got := sent(t, p, ActionDeny, ""); got != `"n\r"` {
		t.Errorf("deny sends %s", got)
	}
	if got := sent(t, p, ActionText, "go on"); got != "text:go on" {
		t.Errorf("text sends %s", got)
	}
	if _, ok := r.TitlePrompt("x-agent", "x"); ok {
		t.Error("a title the rule does not match read as a prompt")
	}
}

// TestParseOptionsReadsTheMenuNearestTheBottom: a numbered list in the
// transcript is not the menu, and a run that does not count down to 1 is not
// a menu at all.
func TestParseOptionsReadsTheMenuNearestTheBottom(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{"plain", []string{"Pick one", "❯ 1. Red", "  2. Green"}, "1 Red|2 Green"},
		{"transcript above", []string{"1. Fix the bug", "2. Add a test", "Proceed?", "│ ❯ 1. Yes │", "│   2. No  │"}, "1 Yes|2 No"},
		{"wrapped label", []string{"1. Yes", "2. Yes, and don't ask again for", "   commands in /src", "3. No", "Esc to cancel"}, "1 Yes|2 Yes, and don't ask again for|3 No"},
		{"no 1", []string{"2. Green", "3. Blue"}, ""},
		{"out of order", []string{"1. Red", "3. Blue"}, ""},
		{"too far apart", []string{"1. Red", "a", "b", "c", "d", "2. Green"}, ""},
		{"parenthesis", []string{"1) Red", "2) Green"}, "1 Red|2 Green"},
		{"none", []string{"nothing here"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, o := range ParseOptions(c.lines) {
				got = append(got, fmt.Sprintf("%d %s", o.N, o.Label))
			}
			if s := strings.Join(got, "|"); s != c.want {
				t.Errorf("got %q, want %q", s, c.want)
			}
		})
	}
}

// TestScreenAnswersFromSource holds the answers written from each harness's
// source to the keys that source binds, on the panel it draws. A rule that
// stops reading the panel answers nothing, and the test fails on it.
func TestScreenAnswersFromSource(t *testing.T) {
	reg := bundledRegistry(t)
	for _, c := range []struct {
		harness string
		tail    []string
		want    map[string]string
	}{
		{
			harness: "kimi",
			tail: []string{
				"agent is requesting approval to run command:",
				"go test ./...",
				"",
				"→ [1] Approve once",
				"  [2] Approve for this session",
				"  [3] Reject",
				"  [4] Reject, tell the model what to do instead",
				"",
				"  ▲/▼ select  1/2/3/4 choose  ↵ confirm",
			},
			want: map[string]string{ActionApprove: `"1"`, ActionApproveAlways: `"2"`, ActionDeny: `"\x1b"`},
		},
		{
			harness: "kimi",
			tail: []string{
				"agent is requesting approval to run command:",
				"go test ./...",
				"",
				"→ [1] Approve once",
				"  [2] Reject",
				"",
				"  ▲/▼ select  1/2/3/4 choose  ↵ confirm",
			},
			want: map[string]string{ActionApprove: `"1"`, ActionDeny: `"\x1b"`},
		},
		{
			harness: "kimi",
			tail: []string{
				"agent is requesting approval to run command:",
				"go test ./...",
				"",
				"→ [1] Reject",
				"  [2] Approve for this session",
				"  [3] Approve once",
				"",
				"  ▲/▼ select  1/2/3/4 choose  ↵ confirm",
			},
			want: map[string]string{ActionApprove: `"3"`, ActionApproveAlways: `"2"`, ActionDeny: `"\x1b"`},
		},
		{
			harness: "gemini-cli",
			tail: []string{
				"╭──────────────────────────────────────╮",
				"│ ?  Shell go test ./...                │",
				"│ Allow execution of: 'go'?            │",
				"│ ● Allow once                          │",
				"│   Allow for this session              │",
				"│   No, suggest changes (esc)           │",
				"╰──────────────────────────────────────╯",
			},
			want: map[string]string{ActionDeny: `"\x1b"`},
		},
	} {
		t.Run(c.harness, func(t *testing.T) {
			p := screenPrompt(t, reg, c.harness, c.tail)
			got := []string{}
			for _, a := range p.Actions() {
				if _, ok := c.want[a]; !ok {
					t.Errorf("offers %s, which the source does not bind", a)
				}
				got = append(got, a)
			}
			for action, want := range c.want {
				if !slices.Contains(got, action) {
					t.Errorf("does not offer %s", action)
					continue
				}
				if s := sent(t, p, action, ""); s != want {
					t.Errorf("%s sends %s, want %s", action, s, want)
				}
			}
		})
	}
}

func TestAntigravityMenus(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct{ name, actions, action, value, keys string }{
		{"command", "approve approve_always deny text", "approve_always", "", "2"},
		{"wrapped", "approve approve_always deny text", "deny", "", "4"},
		{"edit", "approve deny text", "deny", "", "2"},
		{"edit-reject", "approve deny text", "approve", "", "1"},
		{"question", "choose text skip", "choose", "3", "3"},
		{"write-in", "text", "text", "mint", ""},
		{"reason", "text", "text", "stop", ""},
		{"edit-reason", "text", "text", "stop", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("../../harness/testdata/screens/antigravity-" + tc.name + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			_, body, _ := strings.Cut(string(data), "\n---\n")
			lines := strings.Split(strings.TrimSpace(body), "\n")
			p := screenPrompt(t, reg, "antigravity", lines)
			if got := strings.Join(p.Actions(), " "); got != tc.actions {
				t.Fatalf("actions %q", got)
			}
			reply, err := p.Resolve(tc.action, tc.value)
			if err != nil || string(reply.Keys) != tc.keys || reply.Text != tc.value && tc.action == "text" {
				t.Fatalf("%+v %v", reply, err)
			}
			if tc.name == "question" {
				if _, err := p.Resolve("choose", "4"); err == nil {
					t.Fatal("write-in is not a complete answer")
				}
			}
			for i, line := range lines {
				if strings.HasPrefix(line, "> ") {
					lines[i] = "  " + line[2:]
				}
			}
			if p, ok := reg.ScreenPrompt("antigravity", lines, lines); ok && len(p.Actions()) != 0 {
				t.Fatal("answered without a cursor")
			}
		})
	}
}

func TestAntigravityCursorAndAmend(t *testing.T) {
	reg := bundledRegistry(t)
	for _, name := range []string{"command", "edit", "question"} {
		data, err := os.ReadFile("../../harness/testdata/screens/antigravity-" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		_, body, _ := strings.Cut(string(data), "\n---\n")
		body = strings.Replace(strings.TrimSpace(body), "> 1.", "  1.", 1)
		rows := 4
		if name == "edit" {
			rows = 2
		}
		for n := 1; n <= rows; n++ {
			row := fmt.Sprintf("%d. ", n)
			lines := strings.Split(strings.Replace(body, "  "+row, "> "+row, 1), "\n")
			p := screenPrompt(t, reg, "antigravity", lines)
			action, want := "deny", strings.Repeat("\x1b[B", rows-n)+"\t"
			if name == "question" {
				action, want = "text", "4"
				if got := sent(t, p, ActionSkip, ""); got != `"\x1b"` {
					t.Errorf("skip sends %s", got)
				}
			}
			r, err := p.Resolve(action, "later")
			if err != nil || string(r.Move)+string(r.BeforeText) != want || r.Text != "later" {
				t.Fatalf("%s row %d: %+v %v", name, n, r, err)
			}
		}
	}
}

func TestAntigravityOutsideWorkspace(t *testing.T) {
	reg := bundledRegistry(t)
	for _, name := range []string{"create", "create-long", "outside-edit", "read"} {
		t.Run(name, func(t *testing.T) {
			lines := dialogLines(t, "antigravity", name)
			body := strings.Replace(strings.Join(lines, "\n"), "> 1.", "  1.", 1)
			for n := 1; n <= 3; n++ {
				row := fmt.Sprintf("%d. ", n)
				screen := strings.Split(strings.Replace(body, "  "+row, "> "+row, 1), "\n")
				p := screenPrompt(t, reg, "antigravity", screen)
				if strings.Join(p.Actions(), " ") != "approve deny" || sent(t, p, ActionApprove, "") != `"1"` || sent(t, p, ActionDeny, "") != `"3"` || !strings.Contains(strings.Join(p.Detail, " "), "sample.txt") {
					t.Fatalf("cursor %d: %+v", n, p)
				}
			}
			if name == "create-long" {
				for _, cut := range []int{1, 2} {
					if p, ok := reg.ScreenPrompt("antigravity", lines[cut:], lines[cut:]); ok && p.Answerable() {
						t.Errorf("answered with the file out of sight, %d rows cut", cut)
					}
				}
			}
			for _, change := range []string{"Reason: outside workspace", "> 1.", "2. Yes,", "3. No,"} {
				altered := strings.Split(strings.Replace(strings.Join(lines, "\n"), change, "", 1), "\n")
				if p, ok := reg.ScreenPrompt("antigravity", altered, altered); ok && p.Answerable() {
					t.Errorf("answered after removing %q", change)
				}
			}
		})
	}
}

func TestAntigravityRating(t *testing.T) {
	reg := bundledRegistry(t)
	for _, lines := range [][]string{
		{"How's the CLI experience: 1 2 3 0 Skip"},
		{"How’s the CLI experience?", "1  2  3  0 Skip"},
		{"1. Earlier output", "How’s the CLI experience?", "1 2 3 0 Skip"},
		{"How's the CLI experience: 1 2 3 0 Skip", "Context 12%"},
		{"How’s the CLI experience?", "1 2 3 0 Skip", "Context 12%"},
		{"How's the CLI experience so far? Help us", " [1] Good  [2] Fine  [3] Bad  [0] Skip", "? for shortcuts"},
		{"Patches 12 and 13.", " How's the CLI experience so far? Help us", " improve it.", " [1] Good  [2] Fine  [3] Bad  [0] Skip", "? for shortcuts"},
	} {
		p := screenPrompt(t, reg, "antigravity", lines)
		if !p.Whole || p.Kind != "question" || !strings.Contains(p.Message, "rating") || len(p.Options) != 0 ||
			strings.Join(p.Actions(), " ") != "skip" || sent(t, p, ActionSkip, "") != `"0"` {
			t.Fatalf("rating prompt: %+v", p)
		}
		if got := strings.Join(p.Lines, "\n"); strings.Contains(got, "Context") || strings.Contains(got, "shortcuts") {
			t.Errorf("The question holds the status line: %q", p.Lines)
		}
	}
	for _, rows := range [][]string{{"How's the CLI experience: 1 2 3 0 Skip", "> my draft"}, {"How's the CLI experience: 1 2 3 0 Allow"}, {"How's the CLI experience so far?", "[1] Good  [2] Fine  [3] Bad  [0] Skip", "> my draft"}} {
		if p, ok := reg.PanePrompt("antigravity", rows); ok && p.Answerable() {
			t.Errorf("unexpected answer for %q", rows)
		}
	}
}
