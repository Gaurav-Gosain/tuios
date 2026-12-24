package phone

import (
	"slices"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestDecisionAsksInPlainWords: a request asks what the person decides, and
// not for the name of a tool.
func TestDecisionAsksInPlainWords(t *testing.T) {
	for in, want := range map[string][2]string{
		"approve Bash: go test ./...":            {"Run this command?", "go test ./..."},
		"approve shell: ls":                      {"Run this command?", "ls"},
		"approve Write: a.go":                    {"Change this file?", "a.go"},
		"approve Read: a.go":                     {"Read this file?", "a.go"},
		"approve WebFetch: https://go.dev":       {"Open this web page?", "https://go.dev"},
		"approve WebSearch: go 1.27":             {"Search the web?", "go 1.27"},
		"approve mcp__linear__create_issue: Bug": {"Use create issue from linear?", "Bug"},
		"approve Deploy: web":                    {"Use Deploy?", "web"},
		"approve the plan: step one":             {"Allow this action?", "the plan: step one"},
		"":                                       {"Allow this action?", ""},
	} {
		title, rest := Decision(&dc.AttentionItem{Kind: dc.AttentionApproval, Summary: in})
		if title != want[0] || rest != want[1] {
			t.Errorf("%q gives %q, %q", in, title, rest)
		}
	}
}

// TestAlwaysSaysWhatItAllows: the words say what each rule allows and where. A
// rule that has no plain words shows as it is.
func TestAlwaysSaysWhatItAllows(t *testing.T) {
	const local = " in .claude/settings.local.json"
	for rule, want := range map[string][2]string{
		"Bash(go test:*)" + local:                     {"Always allow go test", "Always allow: each command that starts with go test, in this project."},
		"Bash(go test *) for this session":            {"Always allow go test", "Always allow: each command that starts with go test, in this session."},
		"Bash(make) in ~/.claude/settings.json":       {"Always allow make", "Always allow: the command make, in all projects."},
		"Bash(echo $(date)) in .claude/settings.json": {"Always allow echo $(date)", "Always allow: the command echo $(date), in this project, also for others who work on it."},
		"Bash (every call)" + local:                   {"Always allow each command", "Always allow: each command, in this project."},
		"WebFetch(domain:go.dev) for this session":    {"Always allow go.dev", "Always allow: each web page of go.dev, in this session."},
		"mcp__linear__get_issue (every call)" + local: {"Always allow each use of get issue from l...", "Always allow: each use of get issue from linear, in this project."},
		"Bash(git * main)" + local:                    {"Always allow git * main", "Always allow adds this rule: Bash(git * main)" + local + "."},
		"Edit(src/**)" + local:                        {"Always allow src/**", "Always allow adds this rule: Edit(src/**)" + local + "."},
		"Bash(go vet:*)":                              {"Always allow go vet", "Always allow: each command that starts with go vet."},
		"bash go test *":                              {"Always allow bash go test *", "Always allow adds this rule: bash go test *."},
	} {
		if got := alwaysLabel([]string{rule}); got != want[0] {
			t.Errorf("the button of %q is %q", rule, got)
		}
		if got := alwaysLines([]string{rule}); !slices.Equal(got, []string{want[1]}) {
			t.Errorf("the words of %q are %q", rule, got)
		}
	}
	two := []string{"Bash(ls:*)" + local, "Bash(cat:*)" + local}
	if got := alwaysLabel(two); got != "Always allow" {
		t.Errorf("the button of two rules names one: %q", got)
	}
	if got := alwaysLines(two); len(got) != 2 {
		t.Errorf("two rules have the words %q", got)
	}
}

// TestPlaceLine: a request says the folder and the machine.
func TestPlaceLine(t *testing.T) {
	r := Row{Machine: "devbox", Agent: &dc.Agent{Cwd: "/home/me/src/web/"}, Item: &dc.AttentionItem{Kind: dc.AttentionApproval}}
	if got := placeLine(r); got != "In web on devbox." {
		t.Fatal(got)
	}
	r.Item.Kind = dc.AttentionQuestion
	if got := placeLine(r); got != "" {
		t.Fatal(got)
	}
}
