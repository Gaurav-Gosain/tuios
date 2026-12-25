package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type screenFixture struct {
	file    string
	harness string
	want    string
	box     string
	screen  []string
	waits   string
}

const fixtureSeparator = "\n=====\n"

func loadScreenFixtures(t *testing.T) []screenFixture {
	t.Helper()
	var paths []string
	for _, pattern := range []string{"*.txt", filepath.Join("rules", "*.txt")} {
		found, err := filepath.Glob(filepath.Join("testdata", "screens", pattern))
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, found...)
	}
	if len(paths) == 0 {
		t.Fatal("no screen fixtures")
	}
	var out []screenFixture
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for n, chunk := range strings.Split(string(data), fixtureSeparator) {
			name := filepath.Base(p)
			if filepath.Base(filepath.Dir(p)) == "rules" {
				name = "rules/" + name
			}
			if strings.Contains(string(data), fixtureSeparator) {
				name = fmt.Sprintf("%s#%d", name, n+1)
			}
			out = append(out, parseScreenFixture(t, name, chunk))
		}
	}
	return out
}

func parseScreenFixture(t *testing.T, name, chunk string) screenFixture {
	t.Helper()
	head, body, ok := strings.Cut(chunk, "\n---\n")
	if !ok {
		t.Fatalf("%s: no --- line between header and screen", name)
	}
	fx := screenFixture{file: name, screen: strings.Split(body, "\n")}
	for line := range strings.SplitSeq(head, "\n") {
		key, val, _ := strings.Cut(strings.TrimPrefix(line, "# "), ":")
		switch key {
		case "harness":
			fx.harness = strings.TrimSpace(val)
		case "want":
			fx.want = strings.TrimSpace(val)
		case "box":
			fx.box = strings.TrimSpace(val)
			if fx.box != "empty" && fx.box != "draft" && fx.box != "held" {
				t.Errorf("%s: box must be empty, draft or held, not %q", name, fx.box)
			}
		case "waits":
			fx.waits = strings.TrimSpace(val)
		case "how":
			if !strings.HasPrefix(strings.TrimSpace(val), "measured") && !strings.HasPrefix(strings.TrimSpace(val), "derived") {
				t.Errorf("%s: how must start with measured or derived", name)
			}
		}
	}
	if fx.harness == "" || fx.want == "" {
		t.Fatalf("%s: header must name a harness and a want", name)
	}
	return fx
}

func fixtureTail(screen []string, n int) []string {
	var out []string
	for i := len(screen) - 1; i >= 0 && len(out) < n; i-- {
		if line := strings.TrimRight(screen[i], " \t"); line != "" {
			out = append(out, line)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// TestScreenFixtures holds every bundled screen rule to the captured and
// derived screens under testdata/screens.
func TestScreenFixtures(t *testing.T) {
	r := testRegistry(t)
	for _, fx := range loadScreenFixtures(t) {
		t.Run(fx.file, func(t *testing.T) {
			if r.Lookup(fx.harness) == nil {
				t.Fatalf("no manifest %q", fx.harness)
			}
			tail := fixtureTail(fx.screen, r.ScreenLines(fx.harness))
			state, rule, ok := r.Classify(fx.harness, tail)
			got := "none"
			if ok {
				got = state
			}
			if got != fx.want {
				t.Errorf("classified as %s (rule %d), want %s\ntail:\n%s", got, rule, fx.want, strings.Join(tail, "\n"))
			}
		})
	}
}

// TestWaitsOnFixtures holds what every fixture says its agent still runs. A
// fixture with no waits line must read as nothing.
func TestWaitsOnFixtures(t *testing.T) {
	r := testRegistry(t)
	for _, fx := range loadScreenFixtures(t) {
		t.Run(fx.file, func(t *testing.T) {
			tail := fixtureTail(fx.screen, r.ScreenLines(fx.harness))
			if got := r.WaitsOn(fx.harness, tail); got != fx.waits {
				t.Errorf("waits on %q, want %q\ntail:\n%s", got, fx.waits, strings.Join(tail, "\n"))
			}
		})
	}
}

// TestBoxFixtures checks every recorded screen. Without a box label the
// reader must report an unknown box. A needs_input screen is a form, even
// when it has the same borders and blank rows as an empty prompt.
// The plain reader treats ambiguous text as a draft, including two Codex
// prompt markers. Only the mail reader can discard a previous prompt.
func TestBoxFixtures(t *testing.T) {
	r := testRegistry(t)
	seen := map[string]map[string]bool{}
	for _, fx := range loadScreenFixtures(t) {
		t.Run(fx.file, func(t *testing.T) {
			want := Box{Known: fx.box == "empty" || fx.box == "draft", Draft: fx.box == "draft", Form: fx.want == "needs_input" || fx.box == "held"}
			if want.Form && want.Known {
				t.Fatal("a dialog cannot have a prompt box")
			}
			tail := fixtureTail(fx.screen, r.ScreenLines(fx.harness))
			if got := r.ReadBox(fx.harness, tail, nil, -1); got != want {
				t.Errorf("ReadBox = %+v, want %+v", got, want)
			}
			if want.Form || want.Known && !want.Draft {
				screen := fixtureTail(fx.screen, len(fx.screen))
				if got := r.ReadMailBox(fx.harness, screen, nil, 0); got != want {
					t.Errorf("ReadMailBox = %+v, want %+v", got, want)
				}
			}
			if seen[fx.harness] == nil {
				seen[fx.harness] = map[string]bool{}
			}
			seen[fx.harness][fx.box] = true
		})
	}
	for _, id := range r.IDs() {
		if !r.HasBoxRule(id) {
			continue
		}
		for _, kind := range []string{"empty", "draft"} {
			if !seen[id][kind] {
				t.Errorf("%s [prompt_box] has no fixture whose box is %s", id, kind)
			}
		}
	}
}

// TestBoxDraftLeavesFaintTextOut: a placeholder or a suggestion is drawn
// faint, and the daemon hands BoxDraft the screen with those cells blank. The
// box then reads empty, where the same screen as plain text reads a draft.
func TestBoxDraftLeavesFaintTextOut(t *testing.T) {
	r := testRegistry(t)
	tail := []string{"─────", "❯ Try \"fix lint errors\"", "─────", "  ? for shortcuts"}
	shown := []string{"─────", "❯", "─────", "  ? for shortcuts"}
	if draft, known := r.BoxDraft("claude-code", tail, nil); !known || !draft {
		t.Errorf("plain text: draft %v known %v, want a draft", draft, known)
	}
	if draft, known := r.BoxDraft("claude-code", tail, shown); !known || draft {
		t.Errorf("faint left out: draft %v known %v, want an empty box", draft, known)
	}
	codex := []string{"• All tests pass.", "› Ask Codex to fix the build", "  ? for shortcuts"}
	codexShown := []string{"• All tests pass.", "›", "  ? for shortcuts"}
	if draft, known := r.BoxDraft("codex", codex, nil); !known || !draft {
		t.Errorf("codex, plain text: draft %v known %v, want a draft", draft, known)
	}
	if draft, known := r.BoxDraft("codex", codex, codexShown); !known || draft {
		t.Errorf("codex, faint left out: draft %v known %v, want an empty box", draft, known)
	}
	narrow := []string{"• Done.", "› Ask C", "  GPT-", "  6.3-", "  Astra…", "    ⚠ 2"}
	narrowShown := []string{"• Done.", "›", "  GPT-", "  6.3-", "  Astra…", "    ⚠ 2"}
	if draft, known := r.BoxDraft("codex", narrow, narrowShown); !known || draft {
		t.Errorf("codex 0.179.0 at 10 columns: draft %v known %v, want an empty box", draft, known)
	}
	typed := []string{"• Done.", "› fix it", "  GPT-", "  6.3-", "  Astra…", "    ⚠ 2"}
	if draft, known := r.BoxDraft("codex", typed, typed); !known || !draft {
		t.Errorf("codex at 10 columns with typed text: draft %v known %v, want a draft", draft, known)
	}
	if _, known := r.BoxDraft("gemini-cli", tail, nil); known {
		t.Errorf("gemini-cli has no [prompt_box] block and must not judge a box")
	}
	if _, known := r.BoxDraft("claude-code", []string{"no box here"}, nil); known {
		t.Errorf("a screen with no box must not be judged")
	}
}

// TestEveryScreenRuleHasAFixture holds every bundled screen rule to at least
// one fixture it decides. A rule nothing exercises is a rule nobody can tell is
// still right, and a rule that some louder rule always shadows is dead weight
// that a reader would still have to reason about.
func TestEveryScreenRuleHasAFixture(t *testing.T) {
	r := testRegistry(t)
	decided := map[string]map[int]bool{}
	for _, fx := range loadScreenFixtures(t) {
		if r.Lookup(fx.harness) == nil {
			continue
		}
		tail := fixtureTail(fx.screen, r.ScreenLines(fx.harness))
		if state, rule, ok := r.Classify(fx.harness, tail); ok && state == fx.want {
			if decided[fx.harness] == nil {
				decided[fx.harness] = map[int]bool{}
			}
			decided[fx.harness][rule] = true
		}
	}
	for _, id := range r.IDs() {
		m := r.Lookup(id)
		if !m.Screen.Enabled {
			continue
		}
		for i, rule := range m.Screen.Rule {
			if !decided[id][i] {
				t.Errorf("%s screen rule %d (%s, priority %d) decides no fixture under testdata/screens",
					id, i, rule.State, rule.Priority)
			}
		}
	}
}

// TestPromptBoxRegion checks the box region on its own: the body is what sits
// between the last two borders, corners are allowed, and a screen with fewer
// than two borders has no box.
func TestPromptBoxRegion(t *testing.T) {
	for _, tc := range []struct {
		name string
		tail []string
		want []string
	}{
		{"bare rules", []string{"x", "─────", "❯ hi", "─────", "footer"}, []string{"❯ hi"}},
		{"rounded box", []string{"╭───╮", "│ > │", "╰───╯"}, []string{"│ > │"}},
		{"last box wins", []string{"───", "old", "───", "text", "───", "new", "───"}, []string{"new"}},
		{"one border", []string{"❯ hi", "─────"}, nil},
		{"two dashes are not a border", []string{"──", "❯", "──"}, nil},
		{"text is not a border", []string{"- - -", "❯", "=== x"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := regionLines(tc.tail, RegionPromptBox)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("box body %q, want %q", got, tc.want)
			}
		})
	}
}

// TestIdleRuleNeedsProof is the loader's half of the idle policy: an idle
// screen rule that reads the whole tail with only substrings is refused, and
// one that reads the box, or pins the box with a regex, loads.
func TestIdleRuleNeedsProof(t *testing.T) {
	base := "schema_version = 1\nid = \"x-agent\"\n[detect]\ncomm = [\"x-agent\"]\n[screen]\nenabled = true\n"
	for _, tc := range []struct {
		name string
		rule string
		ok   bool
	}{
		{"substring alone", "[[screen.rule]]\nstate = \"idle\"\nall = [\"ready\"]\n", false},
		{"prompt box", "[[screen.rule]]\nstate = \"idle\"\nregion = \"prompt_box\"\nall = [\">\"]\n", true},
		{"regex", "[[screen.rule]]\nstate = \"idle\"\nregex = ['^> $']\n", true},
		{"working needs no proof", "[[screen.rule]]\nstate = \"working\"\nall = [\"busy\"]\n", true},
		{"unknown region", "[[screen.rule]]\nstate = \"working\"\nregion = \"middle\"\nall = [\"busy\"]\n", false},
		{"region on a title rule", "[title]\nenabled = true\n[[title.rule]]\nstate = \"working\"\nregion = \"prompt_box\"\nall = [\"busy\"]\n", false},
		{"done in a notify rule", "[notify]\nenabled = true\n[[notify.rule]]\nstate = \"done\"\nall = [\"finished\"]\n", true},
		{"done in a screen rule", "[[screen.rule]]\nstate = \"done\"\nall = [\"finished\"]\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseManifest("x.toml", []byte(base+tc.rule))
			if (err == nil) != tc.ok {
				t.Errorf("load error %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

// TestNotifyRules checks the bundled notification rules against the words the
// harnesses send.
func TestNotifyRules(t *testing.T) {
	r := testRegistry(t)
	for _, tc := range []struct {
		harness, title, body, want, message string
	}{
		{"claude-code", "Claude Code", "Claude needs your permission to use Bash", "needs_input", "approval: Claude Code: Claude needs your permission to use Bash"},
		{"claude-code", "", "Claude is waiting for your input", "idle", "Claude is waiting for your input"},
		{"claude-code", "", "Build finished", "none", ""},
		{"codex", "", "Approval requested: go test ./...", "needs_input", "approval: Approval requested: go test ./..."},
		{"codex", "", "Codex wants to edit main.go", "needs_input", "approval: Codex wants to edit main.go"},
		{"codex", "", "All tests pass.", "done", "All tests pass."},
		{"gemini-cli", "", "anything", "none", ""},
	} {
		text := NotifyText(tc.title, tc.body)
		state, rule, ok := r.ClassifyNotify(tc.harness, text)
		got := "none"
		if ok {
			got = state
		}
		if got != tc.want {
			t.Errorf("%s %q: got %s, want %s", tc.harness, text, got, tc.want)
			continue
		}
		if ok {
			if msg := r.NotifyRuleMessage(tc.harness, rule, text); msg != tc.message {
				t.Errorf("%s %q: message %q, want %q", tc.harness, text, msg, tc.message)
			}
		}
	}
}
