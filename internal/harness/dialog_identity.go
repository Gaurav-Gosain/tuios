package harness

import (
	"slices"
	"strings"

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
	for end, line := range slices.Backward(rows) {
		if !strings.HasPrefix(strings.TrimSpace(line), "◆") {
			continue
		}
		for i, row := range slices.Backward(rows[:end]) {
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

func dialogStart(id string, rows []string, first int) (int, bool) {
	end := len(rows)
	if first >= 0 {
		end = first
	}
	if id == "goose" {
		return gooseDialogStart(rows)
	}
	if id == "kilo" || id == "opencode" {
		for i, line := range slices.Backward(rows) {
			if strings.HasPrefix(strings.TrimSpace(line), "┃") {
				for i > 0 && strings.HasPrefix(strings.TrimSpace(rows[i-1]), "┃") {
					i--
				}
				return i, true
			}
		}
	}
	if id == "crush" && len(rows) >= 3 && strings.Contains(rows[len(rows)-1], "y yes") {
		return len(rows) - 3, true
	}
	if id == "vibe" && first > 0 && strings.HasSuffix(strings.TrimSpace(rows[first-1]), "?") {
		return first - 1, true
	}
	if id == "pi" || id == "cline" {
		for i, line := range slices.Backward(rows) {
			if strings.HasPrefix(line, " → ") || strings.HasPrefix(line, "  ❯ ") {
				for i > 0 && strings.HasPrefix(rows[i-1], "   ") {
					i--
				}
				return max(0, i-1), true
			}
		}
	}
	for i, line := range slices.Backward(rows[:end]) {
		s := strings.TrimSpace(line)
		if (id == "kimi" || id == "hermes" || id == "copilot" || id == "gemini-cli" || id == "qwen") && (strings.HasPrefix(s, "╭") || strings.HasPrefix(s, "┌")) {
			return i, true
		}
		if strings.HasPrefix(s, "───") {
			if id == "antigravity" && i > 0 && slices.Contains([]string{"Command", "Pending edit", "Create file", "File access", "Question"}, strings.TrimSpace(rows[i-1])) {
				return i - 1, true
			}
			if id == "claude-code" && i+1 < end {
				return i + 1, true
			}
		}
		s = strings.TrimLeft(s, "│ ")
		for _, heading := range dialogHeadings[id] {
			if !strings.HasPrefix(strings.ToLower(s), strings.ToLower(heading)) {
				continue
			}
			if i >= 2 && (id == "antigravity" && strings.TrimSpace(rows[i-2]) == "Accessing workspace:" || id == "codex" && strings.TrimSpace(rows[i-2]) == "Folder access") {
				return i - 2, true
			}
			if id == "codex" && i > 0 && strings.HasPrefix(strings.TrimSpace(rows[i-1]), "> You are in ") {
				return i - 1, true
			}
			if id == "gemini-cli" || id == "qwen" {
				for j := i - 1; j >= 0; j-- {
					prev := strings.TrimSpace(rows[j])
					if strings.HasPrefix(prev, "╭") || strings.HasPrefix(prev, "Shell Command Execution") || strings.HasPrefix(strings.TrimLeft(prev, "│ "), "?  Shell ") {
						return j, true
					}
					if !strings.HasPrefix(prev, "│") && !strings.HasPrefix(rows[j], "  ") {
						break
					}
				}
			}
			return i, true
		}
	}
	return 0, false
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
