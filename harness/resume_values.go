package harness

import (
	"slices"
	"strings"
	"unicode"
)

func resumeValue(id, name, value string) bool {
	if value == "" || strings.HasPrefix(value, "-") || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	switch name {
	case "--add-dir", "--settings":
		if id != "claude-code" && id != "antigravity" && (name != "--add-dir" || id != "codex" && id != "vibe") {
			return false
		}
		if strings.ContainsAny(value, "{}[]\"'=@?") || strings.Contains(value, "://") {
			return false
		}
		return name == "--add-dir" || strings.HasSuffix(value, ".json") || strings.ContainsAny(value, "/\\")
	case "-c", "--config":
		effort, ok := strings.CutPrefix(value, "model_reasoning_effort=")
		if id != "codex" || !ok {
			return false
		}
		switch effort {
		case "low", "medium", "high", "xhigh", "max", "ultra", "persistent":
			return true
		}
		return false
	case "--model", "-m":
		if name == "-m" && id != "codex" || !slices.Contains([]string{"claude-code", "antigravity", "codex", "copilot", "pi", "vibe"}, id) {
			return false
		}
		return !strings.Contains(value, "://") && !strings.ContainsFunc(value, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-._/:[]+", r)
		})
	case "--effort", "--reasoning-effort", "--thinking":
		if !(name == "--effort" && (id == "claude-code" || id == "antigravity") || name == "--reasoning-effort" && id == "copilot" || name == "--thinking" && id == "pi") {
			return false
		}
		return slices.Contains([]string{"off", "none", "minimal", "low", "medium", "high", "xhigh", "max"}, value)
	case "--allowedTools", "--allowed-tools", "--disallowedTools", "--disallowed-tools":
		return id == "claude-code" && toolRules(value)
	case "--permission-mode":
		return id == "claude-code" && slices.Contains([]string{"default", "manual", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"}, value)
	case "--mode":
		return id == "antigravity" && slices.Contains([]string{"accept-edits", "auto", "plan"}, value) ||
			id == "copilot" && slices.Contains([]string{"interactive", "plan", "autopilot"}, value)
	case "--sandbox", "-s":
		return id == "codex" && slices.Contains([]string{"read-only", "workspace-write", "danger-full-access"}, value)
	case "--ask-for-approval", "-a":
		return id == "codex" && slices.Contains([]string{"untrusted", "on-failure", "on-request", "never"}, value)
	case "--agent":
		return id == "vibe" && slices.Contains([]string{"ask", "auto-approve", "smart-approve", "accept-edits"}, value)
	}
	return false
}

func isToolList(name string) bool {
	switch name {
	case "--allowedTools", "--allowed-tools", "--disallowedTools", "--disallowed-tools":
		return true
	}
	return false
}

const maxToolSecretWord = 20

func toolRules(value string) bool {
	if strings.Contains(value, "://") || strings.ContainsAny(value, "\"'=@`$\\") {
		return false
	}
	rules, depth, start := 0, 0, 0
	for i := 0; i <= len(value); i++ {
		switch {
		case i < len(value) && value[i] == '(':
			depth++
			continue
		case i < len(value) && value[i] == ')':
			if depth--; depth < 0 {
				return false
			}
			continue
		case i < len(value) && (depth > 0 || value[i] != ',' && value[i] != ' '):
			continue
		}
		if rule := value[start:min(i, len(value))]; rule != "" {
			if !toolRule(rule) {
				return false
			}
			rules++
		}
		start = i + 1
	}
	return depth == 0 && rules > 0
}

func toolRule(rule string) bool {
	name, args, inner := strings.Cut(rule, "(")
	if inner && !strings.HasSuffix(args, ")") {
		return false
	}
	if name == "" || !strings.HasPrefix(name, "mcp__") && (name[0] < 'A' || name[0] > 'Z') {
		return false
	}
	if strings.ContainsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '*')
	}) {
		return false
	}
	for _, word := range strings.FieldsFunc(args, func(r rune) bool { return strings.ContainsRune(" :*()/.,", r) }) {
		if len(word) >= maxToolSecretWord && strings.ContainsAny(word, "0123456789") {
			return false
		}
	}
	return true
}

// OptionName returns only a flag name, without an attached value.
func OptionName(tok string) string {
	name, _, _ := strings.Cut(tok, "=")
	if len(name) < 2 || name[0] != '-' {
		return ""
	}
	if name[1] != '-' {
		name = name[:2]
	}
	for i := 1; i < len(name); i++ {
		if !resumeTokenByte(name[i]) || strings.ContainsRune("./:+", rune(name[i])) {
			return ""
		}
	}
	return name[:min(len(name), maxLeftName)]
}
