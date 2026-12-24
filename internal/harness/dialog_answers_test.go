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
			if _, err := p.Resolve(ActionApproveAlways, ""); err == nil && !(c.id == "claude-code" && c.name == "command") {
				t.Fatal("offered a permanent setting")
			}
			if _, ok := reg.ScreenPrompt(c.id, []string{"Answered"}, nil); ok {
				t.Fatal("prompt survived dismissal")
			}
		})
	}
}

func TestAlwaysOnSavedScreens(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct{ id, name, key string }{
		{"claude-code", "permission", "2"},
		{"claude-code", "command", "2"},
		{"codex", "approval", "a"},
	} {
		t.Run(tc.id+"/"+tc.name, func(t *testing.T) {
			lines := dialogLines(t, tc.id, tc.name)
			p := screenPrompt(t, reg, tc.id, lines)
			r, err := p.Resolve(ActionApproveAlways, "")
			if err != nil || string(r.Keys) != tc.key || len(r.Move) != 0 {
				t.Fatalf("Always sent %+v, want %q: %v", r, tc.key, err)
			}
		})
	}
}

func TestMCPFromOppositeRow(t *testing.T) {
	reg := bundledRegistry(t)
	load := func(name string) Prompt {
		return screenPrompt(t, reg, "claude-code", dialogLines(t, "claude-code", name))
	}
	decline, accept := load("mcp-no"), load("mcp-yes")
	move, err := decline.Resolve(ActionApprove, "")
	if err != nil || string(move.Move) != "\x1b[D" || !decline.SameMenu(accept) {
		t.Fatalf("approve from Decline must move left first: %+v, %v", move, err)
	}
	confirm, err := accept.Resolve(ActionApprove, "")
	if err != nil || len(confirm.Move) != 0 || string(confirm.Keys) != "\r" {
		t.Fatalf("approve on Accept must press Enter: %+v, %v", confirm, err)
	}
	cancel, err := accept.Resolve(ActionDeny, "")
	if err != nil || len(cancel.Move) != 0 || string(cancel.Keys) != "\x1b" {
		t.Fatalf("deny from Accept must press Esc: %+v, %v", cancel, err)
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
				if _, err := p.Resolve(ActionChoose, "2"); err == nil && tc.id == "codex" {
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
	multi, submit := load("multi"), load("submit")
	if multi.SameMenu(submit) {
		t.Fatal("ignored changed checkboxes")
	}
}

func TestOtherDialogs(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct{ id, name, action, value, keys string }{
		{"hermes", "command", "deny", "", "4"},
		{"hermes", "choices", "choose", "2", "2"},
		{"hermes", "confirm", "approve", "", "1"},
		{"kilo", "permission", "deny", "", "\x1b"},
		{"kilo", "choice", "choose", "2", "2"},
		{"kilo", "multi", "choose", "3", "\t"},
		{"kilo", "review", "approve", "", "\r"},
		{"kimi", "choice", "choose", "1", "1"},
		{"pi", "selector", "choose", "1", "\r"},
		{"copilot", "folder", "approve", "", "1"},
		{"opencode", "reject", "deny", "", "\x1b"},
		{"gemini-cli", "numbered", "approve", "", "1"},
		{"crush", "yes-no", "approve", "", "y"},
		{"cline", "choices", "choose", "3", "3"},
		{"goose", "allow", "deny", "", "\r"},
		{"letta", "bash", "approve", "", "1"},
		{"maki", "once", "approve", "", "y"},
		{"qwen", "numbered", "approve", "", "1"},
		{"vibe", "permission", "approve", "", "y"},
		{"vibe", "question", "choose", "2", "2"},
	} {
		t.Run(tc.id+"/"+tc.name, func(t *testing.T) {
			lines := dialogLines(t, tc.id, tc.name)
			p, ok := reg.ScreenPrompt(tc.id, lines[max(0, len(lines)-reg.ScreenLines(tc.id)):], lines)
			if !ok {
				t.Fatal("no prompt")
			}
			r, err := p.Resolve(tc.action, tc.value)
			if err != nil || string(r.Keys) != tc.keys {
				t.Fatalf("%+v %v", r, err)
			}
			if _, err := p.Resolve(ActionApproveAlways, ""); err == nil {
				t.Fatal("permanent approval")
			}
			if _, err := p.Resolve(ActionChoose, "9"); err == nil {
				t.Fatal("missing row")
			}
			after := []string{"Command complete", ">"}
			if _, ok := reg.ScreenPrompt(tc.id, after, after); ok {
				t.Fatal("prompt survived dismissal")
			}
		})
	}
}

func TestCodexConfirmAndNotes(t *testing.T) {
	reg := bundledRegistry(t)
	lines := dialogLines(t, "codex", "unanswered")
	for _, cursor := range []int{1, 2} {
		body := strings.Replace(strings.Join(lines, "\n"), "› ", "  ", 1)
		label := strconv.Itoa(cursor) + ". "
		p := screenPrompt(t, reg, "codex", strings.Split(strings.Replace(body, "  "+label, "› "+label, 1), "\n"))
		for _, choice := range []string{"1", "2"} {
			r, err := p.Resolve(ActionChoose, choice)
			if err != nil || string(r.Keys) != "\r" || len(r.Move) > 0 != (choice != strconv.Itoa(cursor)) {
				t.Fatalf("cursor %d choice %s: %+v, %v", cursor, choice, r, err)
			}
		}
	}
	lines = dialogLines(t, "codex", "notes")
	p := screenPrompt(t, reg, "codex", lines)
	if !p.TextEditor() || !strings.Contains(p.Message, "Red") || sent(t, p, ActionText, "Purple") != "text:Purple" {
		t.Fatal("note does not name the selected option")
	}
	filled := strings.Replace(strings.Join(lines, "\n"), "› Add notes", "› Purple", 1)
	typed := screenPrompt(t, reg, "codex", strings.Split(filled, "\n"))
	if typed.Answerable() || !p.SameMenu(typed) {
		t.Fatal("would overwrite an existing note")
	}
}

func TestMenuMovement(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct{ id, name, action, value, move string }{
		{"pi", "selector", "choose", "3", "\x1b[B\x1b[B"},
		{"goose", "allow", "approve", "", "\x1b[A"},
		{"goose", "allow", "deny", "", "\x1b[B"},
		{"claude-code", "submit", "choose", "1", "\x1b[A\x1b[A"},
	} {
		lines := dialogLines(t, tc.id, tc.name)
		p := screenPrompt(t, reg, tc.id, lines)
		r, err := p.Resolve(tc.action, tc.value)
		if err != nil || string(r.Move) != tc.move {
			t.Fatalf("%s %s: %+v %v", tc.id, tc.action, r, err)
		}
	}
}

func TestMenuStopsAtChangedRows(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct{ id, name, old, new string }{
		{"claude-code", "question", "Green", "Orange"},
		{"claude-code", "multi", "[ ] Green", "[✔] Green"},
		{"claude-code", "mcp-no", "Use blue?", "Use green?"},
		{"codex", "notes", "Red", "Yellow"},
		{"pi", "selector", "Blue", "Red"},
		{"goose", "allow", "○ Deny", "○ Always Allow"},
	} {
		lines := dialogLines(t, tc.id, tc.name)
		p := screenPrompt(t, reg, tc.id, lines)
		next := strings.Split(strings.Replace(strings.Join(lines, "\n"), tc.old, tc.new, 1), "\n")
		q, ok := reg.ScreenPrompt(tc.id, next, next)
		if ok && p.SameMenu(q) && q.Answerable() {
			t.Errorf("%s %s still accepts the old answer", tc.id, tc.name)
		}
	}
}

func TestSavedPromptShortcuts(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct {
		id          string
		index       int
		action, key string
	}{
		{"codex", 0, "deny", "2"},
		{"codex", 2, "skip", "\x1b"},
		{"codex", 3, "skip", "\x1b"},
		{"cline", 2, "approve", "y"},
		{"cline", 2, "deny", "n"},
		{"goose", 2, "approve", "y"},
		{"goose", 2, "deny", "n"},
		{"maki", 1, "skip", "\x1b"},
	} {
		data, err := os.ReadFile("../../harness/testdata/screens/rules/" + tc.id + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		_, body, _ := strings.Cut(strings.Split(string(data), "\n=====\n")[tc.index], "\n---\n")
		lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
		p := screenPrompt(t, reg, tc.id, lines)
		r, err := p.Resolve(tc.action, "")
		if err != nil || string(r.Keys) != tc.key {
			t.Errorf("%s %d: %+v %v", tc.id, tc.index, r, err)
		}
	}
}
