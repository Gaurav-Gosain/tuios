package harness

import (
	"strings"
	"testing"
)

// TestAnswersAreCheckedAtLoad: a mistake in an answers block names the file
// at load, rather than pressing the wrong key later.
func TestAnswersAreCheckedAtLoad(t *testing.T) {
	cases := map[string]string{
		"on a working rule": `
[screen]
enabled = true
[[screen.rule]]
state = "working"
all = ["x"]
[screen.rule.answers]
deny = { keys = ["esc"] }
`,
		"an unknown key": `
[screen]
enabled = true
[[screen.rule]]
state = "needs_input"
all = ["x"]
[screen.rule.answers]
deny = { keys = ["hyper+q"] }
`,
		"an answer naming nothing": `
[screen]
enabled = true
[[screen.rule]]
state = "needs_input"
all = ["x"]
[screen.rule.answers]
approve = {}
`,
		"an unknown choose mode": `
[screen]
enabled = true
[[screen.rule]]
state = "needs_input"
all = ["x"]
[screen.rule.answers]
choose = "arrows"
`,
		"an option on a title rule": `
[title]
enabled = true
[[title.rule]]
state = "needs_input"
any = ["x"]
[title.rule.answers]
approve = { option = "yes" }
`,
		"answers on a notify rule": `
[notify]
enabled = true
[[notify.rule]]
state = "needs_input"
any = ["x"]
[notify.rule.answers]
deny = { keys = ["esc"] }
`,
		"too many keys": `
[screen]
enabled = true
[[screen.rule]]
state = "needs_input"
all = ["x"]
[screen.rule.answers]
deny = { keys = ["a","b","c","d","e","f","g","h","i"] }
`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseManifest("x.toml", []byte(manifestHead+body)); err == nil {
				t.Fatal("the manifest loaded")
			} else if !strings.Contains(err.Error(), "answers") {
				t.Errorf("the error does not name the answers block: %v", err)
			}
		})
	}
}

func TestAnswerKeyBytes(t *testing.T) {
	for name, want := range map[string]string{"esc": "\x1b", "Enter": "\r", "y": "y", "Y": "Y", "2": "2", "tab": "\t"} {
		if got, ok := AnswerKeyBytes(name); !ok || string(got) != want {
			t.Errorf("%q gives %q %v, want %q", name, got, ok, want)
		}
	}
	for _, bad := range []string{"", "\x1b", "ctrl+c", " ", "yy"} {
		if _, ok := AnswerKeyBytes(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

// TestAnswersNeverShareTheirKeys reads every bundled rule that answers a
// prompt. Two answers that press the same keys, or that name the same option,
// do the same thing, so one of them does the opposite of its name.
//
// Negative control: deny = { keys = ["enter"] } in the folder trust rule of
// Antigravity with the cursor on Yes.
func TestAnswersNeverShareTheirKeys(t *testing.T) {
	r := testRegistry(t)
	for _, id := range r.IDs() {
		m := r.Lookup(id)
		for block, rules := range map[string][]ScreenRule{"screen": m.Screen.Rule, "title": m.Title.Rule} {
			for i, rl := range rules {
				names := []string{ActionApprove, ActionApproveAlways, ActionDeny, ActionSkip}
				answers := []*Answer{rl.Answers.Approve, rl.Answers.ApproveAlways, rl.Answers.Deny, rl.Answers.Skip}
				for a := range answers {
					for b := a + 1; b < len(answers); b++ {
						x, y := answers[a], answers[b]
						if x == nil || y == nil {
							continue
						}
						xk, xerr := x.KeyBytes()
						yk, yerr := y.KeyBytes()
						if xerr != nil || yerr != nil {
							t.Fatalf("%s %s rule %d: %v, %v", id, block, i, xerr, yerr)
						}
						if len(xk) > 0 && string(xk) == string(yk) || x.Option != "" && x.Option == y.Option {
							t.Errorf("%s %s rule %d: %s and %s are the same answer: keys %q, option %q", id, block, i, names[a], names[b], xk, x.Option)
						}
					}
				}
			}
		}
	}
}
