package harness

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func dialogLines(t *testing.T, id, name string) []string {
	t.Helper()
	data, err := os.ReadFile("../../harness/testdata/screens/" + id + "-" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(data), "\n---\n")
	var lines []string
	for line := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestDialogAnswers(t *testing.T) {
	reg := bundledRegistry(t)
	for _, c := range []struct{ id, name, action, value, keys string }{
		{"claude-code", "question", "choose", "2", "2"},
		{"claude-code", "pages", "choose", "3", "3"},
		{"claude-code", "review", "choose", "1", "1"},
		{"claude-code", "multi", "choose", "2", "2"},
		{"claude-code", "submit", "choose", "5", "\r"},
		{"claude-code", "editor", "text", "Purple", ""},
		{"claude-code", "exit-plan", "approve", "", "1"},
		{"claude-code", "mcp-yes", "approve", "", "\r"},
		{"claude-code", "mcp-no", "deny", "", "\x1b"},
		{"claude-code", "command", "approve", "", "1"},
		{"codex", "command", "approve", "", "y"},
		{"codex", "pages", "choose", "2", "2"},
		{"codex", "last", "choose", "1", "1"},
		{"codex", "question", "choose", "4", "4"},
		{"codex", "plan", "choose", "3", "3"},
		{"codex", "mention", "skip", "", "\x1b"},
	} {
		t.Run(c.id+"/"+c.name, func(t *testing.T) {
			lines := dialogLines(t, c.id, c.name)
			p, ok := reg.ScreenPrompt(c.id, lines[max(0, len(lines)-reg.ScreenLines(c.id)):], lines)
			if !ok {
				t.Fatal("no prompt")
			}
			reply, err := p.Resolve(c.action, c.value)
			if err != nil || string(reply.Keys) != c.keys || c.action == "text" && reply.Text != c.value {
				t.Fatalf("%+v %v", reply, err)
			}
			if _, err := p.Resolve(ActionChoose, "9"); err == nil {
				t.Fatal("accepted missing row")
			}
			if _, err := p.Resolve(ActionApproveAlways, ""); err == nil {
				t.Fatal("offered a permanent setting")
			}
			if _, ok := reg.ScreenPrompt(c.id, []string{"Answered"}, nil); ok {
				t.Fatal("prompt survived dismissal")
			}
		})
	}
}

func TestDialogCursor(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct {
		id, name, mark string
		rows           int
	}{
		{"claude-code", "pages", "❯", 3}, {"claude-code", "multi", "❯", 3}, {"claude-code", "review", "❯", 2}, {"claude-code", "command", "❯", 4}, {"codex", "pages", "›", 4}, {"codex", "plan", "›", 3}, {"codex", "command", "›", 3},
	} {
		lines := dialogLines(t, tc.id, tc.name)
		body := strings.ReplaceAll(strings.Join(lines, "\n"), tc.mark+" ", "  ")
		for n := 1; n <= tc.rows; n++ {
			label := strconv.Itoa(n) + ". "
			moved := strings.Replace(body, "  "+label, tc.mark+" "+label, 1)
			p := screenPrompt(t, reg, tc.id, strings.Split(moved, "\n"))
			if tc.name == "command" {
				if _, err := p.Resolve(ActionChoose, "2"); err == nil {
					t.Fatal("accepted persistent approval")
				}
				if _, err := p.Resolve(ActionApprove, ""); err != nil {
					t.Fatal(err)
				}
			} else if got := sent(t, p, ActionChoose, "1"); got != `"1"` {
				t.Fatal(got)
			}
		}
	}
	for _, name := range []string{"multi", "pages"} {
		lines := dialogLines(t, "claude-code", name)
		body := strings.ReplaceAll(strings.Join(lines, "\n"), "❯ ", "  ")
		p := screenPrompt(t, reg, "claude-code", strings.Split(body, "\n"))
		if p.Answerable() {
			t.Fatal("accepted a missing cursor")
		}
	}
	load := func(name string) Prompt {
		return screenPrompt(t, reg, "claude-code", dialogLines(t, "claude-code", name))
	}
	editor := load("editor")
	question := load("question")
	reply, err := question.Resolve(ActionText, "Purple")
	if err != nil || string(reply.BeforeText) != "4" || !question.SameMenu(editor) || !editor.TextEditor() {
		t.Fatal("wrong editor")
	}
	reply, err = editor.Resolve(ActionChoose, "2")
	if err != nil || string(reply.Move) != "\x1b[A" || string(reply.Keys) != "2" {
		t.Fatal("typed a digit in the editor")
	}
	no, yes := load("mcp-no"), load("mcp-yes")
	reply, err = no.Resolve(ActionApprove, "")
	if err != nil || string(reply.Move) != "\x1b[D" || !no.SameMenu(yes) {
		t.Fatal("accepted Decline")
	}
	multi, submit := load("multi"), load("submit")
	if multi.SameMenu(submit) {
		t.Fatal("ignored changed checkboxes")
	}
}
