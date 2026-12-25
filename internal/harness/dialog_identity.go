package harness

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

var statusRow = lazyre.New(`(?i)^(?:(?:clock|time|status|cost)[: ]+)?(?:[0-9]{1,2}:[0-9]{2}(?::[0-9]{2})?|\$[0-9]+(?:\.[0-9]+)?|(?:⚑ *)?[0-9]+ needs? you)(?:\s|$)`)

var footerCount = lazyre.New(`(esc to cancel)\s+(?:⚑ *)?[0-9]+ needs? you(\s*[│┃]?)$`)

func DialogRows(id string, rows []string) []string {
	for len(rows) > 0 {
		last := strings.TrimSpace(rows[len(rows)-1])
		if id == "antigravity" && len(rows) > 1 && strings.Contains(rows[len(rows)-2], "Navigate · enter Confirm") && strings.Contains(last, " · ") {
			rows = rows[:len(rows)-1]
			continue
		}
		if statusRow().MatchString(last) || id == "maki" && (strings.HasPrefix(last, "[PLAN]") || strings.HasPrefix(last, "[BUILD]")) {
			rows = rows[:len(rows)-1]
			continue
		}
		break
	}
	for i := max(0, len(rows)-2); i < len(rows); i++ {
		if strings.Contains(rows[i], "needs you") && footerCount().MatchString(rows[i]) {
			rows = slices.Clone(rows)
			rows[i] = footerCount().ReplaceAllString(rows[i], "$1$2")
		}
	}
	return rows
}

var dialogHeadings = map[string][]string{
	"antigravity": {"Accessing workspace:", "Do you trust the contents of this project?"},
	"claude-code": {"Bash command", "Edit file", "Create file", "Write file", "Trust this repository?", "Trust this folder?", "Adding a new directory:", "Do you trust the files in this folder", "Exit plan mode?", "Would you like to proceed", "Ask ", "MCP server "},
	"codex":       {"Would you like to ", "Question ", "Submit with unanswered questions?", "Implement this plan?", "Hooks need review", "Update available", "Mentions", "Trust this folder?", "Do you trust the contents of this directory?"},
	"cline":       {"Cline needs permission"},
	"copilot":     {"Confirm folder trust"},
	"gemini-cli":  {"?  Shell ", "Shell Command Execution", "Apply this change?", "Allow execution of", "Do you want to proceed?"},
	"hermes":      {"Dangerous Command", "Confirm action", "Hermes needs your input"},
	"kimi":        {"agent is requesting approval", "Requesting approval:"},
	"letta":       {"Run this command?"},
	"maki":        {"Permission required", "Plan complete"},
	"qwen":        {"Shell Command Execution", "Apply this change?", "Allow execution of", "Do you want to proceed?"},
}

func gooseDialogStart(rows []string) (int, bool) {
	for end := len(rows) - 1; end >= 0; end-- {
		line := rows[end]
		if !strings.HasPrefix(strings.TrimSpace(line), "◆") {
			continue
		}
		for i := len(rows[:end]) - 1; i >= 0; i-- {
			row := rows[:end][i]
			s := strings.TrimSpace(row)
			if strings.HasPrefix(s, "◆") || strings.HasPrefix(s, "◇") || s == "└" {
				break
			}
			if strings.HasPrefix(s, "───") && strings.Contains(s, " | ") {
				return i, i+1 < end && !strings.HasPrefix(strings.TrimSpace(rows[i+1]), "Reason:")
			}
			if strings.HasPrefix(s, "command:") || strings.HasPrefix(s, "About to run:") {
				_, command, _ := strings.Cut(s, ":")
				if clippedOperation(command) {
					return 0, false
				}
				if i > 0 && strings.HasPrefix(strings.TrimSpace(rows[i-1]), "───") {
					i--
				}
				return i, true
			}
			if strings.HasSuffix(s, " extension needs an answer.") {
				return i, true
			}
		}
		break
	}
	return 0, false
}

type dialogEdge struct {
	start int
	found bool
	whole bool
}

func wholeEdge(start int) dialogEdge { return dialogEdge{start: start, found: true, whole: true} }

func ruleAtMargin(line string) bool {
	return strings.HasPrefix(line, "───") && strings.Trim(line, "─ ") == ""
}

func boxTop(rows []string, from int) (int, bool) {
	if from < 0 || from >= len(rows) {
		return 0, false
	}
	side := func(line string) (int, rune) {
		for i, r := range []rune(line) {
			if r != ' ' {
				return i, r
			}
		}
		return -1, 0
	}
	col, r := side(rows[from])
	if r != '│' {
		return 0, false
	}
	for i := from - 1; i >= 0; i-- {
		at, r := side(rows[i])
		if at != col {
			return 0, false
		}
		switch r {
		case '│':
		case '╭', '┌':
			return i, true
		default:
			return 0, false
		}
	}
	return 0, false
}

const barDialogRows = 14

func barDialog(rows, screen []string) dialogEdge {
	barred := func(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), "┃") }
	last := func(lines []string) int {
		for i := len(lines) - 1; i >= 0; i-- {
			line := lines[i]
			if barred(line) {
				return i
			}
		}
		return -1
	}
	end, bottom := last(rows), last(screen)
	if end < 0 || bottom < 0 {
		return dialogEdge{}
	}
	top := bottom
	for top > 0 && barred(screen[top-1]) {
		top--
	}
	n := bottom - top + 1
	return dialogEdge{start: max(end-n+1, 0), found: true, whole: n < barDialogRows}
}

var antigravityHeadings = []string{"Command", "Pending edit", "Create file", "File access", "Question"}

func antigravityEdge(rows, screen []string) dialogEdge {
	at, n := 0, 0
	for i := len(rows) - 2; i >= 0; i-- {
		if slices.Contains(antigravityHeadings, rows[i]) && ruleAtMargin(rows[i+1]) {
			at = i
			n++
		}
	}
	if n == 0 {
		return dialogEdge{}
	}
	edge := dialogEdge{start: at, found: true}
	for i := 1; i+1 < len(screen); i++ {
		if n == 1 && strings.TrimRight(screen[i], " \t") == rows[at] && ruleAtMargin(screen[i+1]) {
			above := ansi.StringWidth(strings.TrimRight(screen[i-1], " \t"))
			edge.whole = above == 0 || above+1+len(rows[at]) <= ansi.StringWidth(strings.TrimSpace(screen[i+1]))
		}
	}
	return edge
}

func headingEdge(id string, rows []string) (edge dialogEdge, n int) {
	heading := 0
	for i, line := range rows {
		s := strings.TrimSpace(line)
		if id != "claude-code" {
			s = strings.TrimLeft(s, "│ ")
		}
		s = strings.ToLower(s)
		at := -1
		for idx, h := range dialogHeadings[id] {
			if strings.HasPrefix(s, strings.ToLower(h)) {
				at = idx
				break
			}
		}
		if at < 0 {
			continue
		}
		if edge.found {
			if at == heading {
				n++
			}
			continue
		}
		heading, n = at, 1
		switch {
		case i >= 2 && id == "codex" && strings.TrimSpace(rows[i-2]) == "Folder access":
			i -= 2
		case i >= 1 && id == "codex" && strings.HasPrefix(strings.TrimSpace(rows[i-1]), "> You are in "):
			i--
		}
		edge = dialogEdge{start: i, found: true}
	}
	return edge, n
}

func findDialog(id string, rows []string, first int, screen []string) dialogEdge {
	end := len(rows)
	if first >= 0 {
		end = first
	}
	last := end - 1
	if first >= 0 {
		last = first
	}
	if top, ok := boxTop(rows, last); ok {
		return wholeEdge(top)
	}
	switch id {
	case "claude-code", "pi", "letta":
		above := end
		if id == "pi" {
			for i := len(rows) - 1; i >= 0; i-- {
				line := rows[i]
				if strings.HasPrefix(line, " → ") {
					above = i
					break
				}
			}
		}
		for i := above - 2; i >= 0; i-- {
			if !ruleAtMargin(rows[i]) {
				continue
			}
			if id == "letta" && !strings.HasPrefix(strings.TrimSpace(rows[i+1]), "Run this command?") {
				break
			}
			return wholeEdge(i + 1)
		}
	case "goose":
		start, ok := gooseDialogStart(rows)
		return dialogEdge{start: start, found: ok}
	case "kilo", "opencode":
		return barDialog(rows, screen)
	case "antigravity":
		if edge := antigravityEdge(rows, screen); edge.found {
			return edge
		}
	case "crush":
		if len(rows) >= 3 && strings.Contains(rows[len(rows)-1], "y yes") {
			return dialogEdge{start: len(rows) - 3, found: true}
		}
	case "vibe":
		if first > 0 && strings.HasSuffix(strings.TrimSpace(rows[first-1]), "?") {
			return dialogEdge{start: first - 1, found: true}
		}
	}
	if id == "pi" || id == "cline" {
		for i := len(rows) - 1; i >= 0; i-- {
			line := rows[i]
			if strings.HasPrefix(line, " → ") || strings.HasPrefix(line, "  ❯ ") {
				for i > 0 && strings.HasPrefix(rows[i-1], "   ") {
					i--
				}
				return dialogEdge{start: max(0, i-1), found: true}
			}
		}
	}
	edge, n := headingEdge(id, rows[:end])
	edge.whole = n == 1 && (id == "antigravity" || id == "codex" && !strings.Contains(rows[edge.start], "make the following edits"))
	return edge
}

var clippedText = lazyre.New(`(?i)(?:…|\.\.\.).*\b[0-9]+ (?:more )?(?:lines?|rows?|chars|characters)\b|\b[0-9]+ (?:more )?(?:lines?|rows?) (?:hidden|omitted|truncated|not shown)|\^[a-z] view all|ctrl\+[a-z] to (?:expand|view|show)|…$`)

var scrolledText = lazyre.New(`(?i)[↑↓] *[0-9]+ more|show more lines|[↑↓→←] scroll`)

func clippedDialog(rows []string, first int) bool {
	for i, line := range rows {
		s := strings.TrimRight(strings.TrimSpace(line), "│┃ ")
		if scrolledText().MatchString(s) || (first < 0 || i < first) && clippedText().MatchString(s) {
			return true
		}
	}
	return false
}

func nestedBox(tail, inside []string) bool {
	if len(inside) == 0 {
		return true
	}
	for _, line := range tail {
		left, _, ok := strings.Cut(line, strings.TrimSpace(inside[0]))
		if ok && strings.Count(left, "│")+strings.Count(left, "┃") > 1 {
			return true
		}
	}
	return false
}

func identityRows(id string, rows []string, first int) []string {
	out := slices.Clone(rows)
	gooseMenu := false
	for i, line := range out {
		s := strings.TrimSpace(line)
		switch {
		case id == "antigravity" && i > first && strings.HasPrefix(s, "esc to cancel"):
			out[i] = "esc to cancel"
		case id == "antigravity" && i > first && strings.HasPrefix(s, "↑/↓ Navigate"):
			out[i] = strings.Replace(s, " · tab Amend · f full diff", " · f full diff", 1)
		case id == "qwen" && i == len(rows)-1 && strings.HasSuffix(s, "Waiting for user confirmation..."):
			out[i] = "Waiting for user confirmation..."
		case first >= 0 && i >= first:
			if _, _, ok := parseOptionLine(line); ok {
				out[i] = strings.TrimLeft(s, "│┃ "+OptionCursors)
			} else if s == "❯    Submit" || s == "Submit" {
				out[i] = "Submit"
			}
		case id == "goose" && strings.HasPrefix(s, "◆"):
			gooseMenu = true
		case gooseMenu && strings.HasPrefix(s, "│"):
			out[i] = strings.ReplaceAll(s, "● ", "○ ")
		case id == "pi" && (strings.HasPrefix(line, " → ") || strings.HasPrefix(line, "   ")):
			out[i] = strings.TrimPrefix(strings.TrimPrefix(line, " → "), "   ")
		case id == "cline" && (strings.HasPrefix(line, "  ❯ ") || strings.HasPrefix(line, "    ")):
			out[i] = strings.TrimPrefix(strings.TrimPrefix(line, "  ❯ "), "    ")
		case id == "claude-code" && i == len(rows)-2 && strings.Contains(s, "Accept") && strings.Contains(s, "Decline"):
			out[i] = strings.Join(strings.Fields(strings.ReplaceAll(s, "❯", "")), " ")
		case id == "antigravity" || id == "claude-code":
			label := strings.TrimLeft(s, "❯> ")
			if label == "No, exit" || strings.HasPrefix(label, "Yes, I trust this ") {
				out[i] = label
			}
		}
	}
	return out
}

func (p Prompt) SameQuestion(other Prompt) bool {
	if p.Source != other.Source {
		return false
	}
	if p.SameMenu(other) {
		return true
	}
	if !slices.Equal(p.Options, other.Options) {
		return false
	}
	if p.Source == PromptSourceTitle {
		return slices.Equal(p.Lines, other.Lines)
	}
	if p.question == nil || other.question == nil {
		return p.Kind == other.Kind
	}
	return slices.Equal(p.question, other.question)
}
