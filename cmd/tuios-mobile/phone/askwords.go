package phone

import (
	"path"
	"slices"
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/oneline"
	"github.com/Gaurav-Gosain/tuios/internal/risk"
)

type toolKind int

const (
	toolOther toolKind = iota
	toolCommand
	toolChange
	toolRead
	toolFetch
	toolSearch
)

var toolKinds = map[string]toolKind{
	"bash": toolCommand, "shell": toolCommand, "exec": toolCommand, "exec_command": toolCommand, "local_shell": toolCommand,
	"edit": toolChange, "write": toolChange, "multiedit": toolChange, "notebookedit": toolChange,
	"read": toolRead, "webfetch": toolFetch, "websearch": toolSearch,
}

func toolOf(it *dc.AttentionItem) (tool, rest string) {
	s := summary(it)
	tool, rest, ok := strings.Cut(s, ":")
	if !ok || tool == "" || strings.ContainsAny(tool, " \t") {
		return "", s
	}
	return tool, strings.TrimSpace(rest)
}

// Decision is the question that an approval asks, such as "Run this command?",
// and what it is about.
func Decision(it *dc.AttentionItem) (title, command string) {
	if it == nil {
		return "", ""
	}
	tool, rest := toolOf(it)
	if tool == "" {
		return "Allow this action?", rest
	}
	switch toolKinds[strings.ToLower(tool)] {
	case toolCommand:
		return "Run this command?", rest
	case toolChange:
		return "Change this file?", rest
	case toolRead:
		return "Read this file?", rest
	case toolFetch:
		return "Open this web page?", rest
	case toolSearch:
		return "Search the web?", rest
	}
	return "Use " + toolName(tool) + "?", rest
}

// runs reports whether a request is for a shell command.
func runs(it *dc.AttentionItem) bool {
	if it == nil {
		return false
	}
	tool, _ := toolOf(it)
	return toolKinds[strings.ToLower(tool)] == toolCommand
}

func toolName(tool string) string {
	rest, ok := strings.CutPrefix(tool, "mcp__")
	server, name, found := strings.Cut(rest, "__")
	if !ok || !found || server == "" || name == "" {
		return tool
	}
	return strings.ReplaceAll(name, "_", " ") + " from " + strings.ReplaceAll(server, "_", " ")
}

type alwaysRule struct {
	tool, content string
	every         bool
	place         string
}

var rulePlaces = []struct{ end, words string }{
	{" for this session", "in this session"},
	{" in .claude/settings.local.json", "in this project"},
	{" in .claude/settings.json", "in this project, also for others who work on it"},
	{" in ~/.claude/settings.json", "in all projects"},
	{"", ""},
}

func readRule(line string) (alwaysRule, bool) {
	line = strings.TrimSpace(line)
	for _, p := range rulePlaces {
		rule, ok := strings.CutSuffix(line, p.end)
		if !ok {
			continue
		}
		if tool, ok := strings.CutSuffix(rule, " (every call)"); ok {
			return alwaysRule{tool: tool, every: true, place: p.words}, tool != ""
		}
		tool, content, ok := strings.Cut(strings.TrimSuffix(rule, ")"), "(")
		return alwaysRule{tool: tool, content: content, place: p.words}, ok && strings.HasSuffix(rule, ")") && tool != "" && content != ""
	}
	return alwaysRule{}, false
}

func (r alwaysRule) prefix() (string, bool) {
	p, ok := strings.CutSuffix(r.content, ":*")
	if !ok {
		p, ok = strings.CutSuffix(r.content, " *")
	}
	return p, ok && p != "" && !strings.Contains(p, "*")
}

func (r alwaysRule) words() (string, bool) {
	kind := toolKinds[strings.ToLower(r.tool)]
	switch {
	case r.every && kind == toolCommand:
		return "each command", true
	case r.every && kind == toolChange:
		return "each change of a file", true
	case r.every && kind == toolRead:
		return "each file that it reads", true
	case r.every && kind == toolFetch:
		return "each web page", true
	case r.every && kind == toolSearch:
		return "each web search", true
	case r.every:
		return "each use of " + toolName(r.tool), true
	case kind == toolCommand:
		if p, ok := r.prefix(); ok {
			return "each command that starts with " + p, true
		}
		return "the command " + r.content, !strings.Contains(r.content, "*")
	case kind == toolFetch:
		site, ok := strings.CutPrefix(r.content, "domain:")
		return "each web page of " + site, ok && site != "" && !strings.Contains(site, "*")
	}
	return "", false
}

func alwaysLines(scope []string) []string {
	out := make([]string, 0, len(scope))
	for _, line := range scope {
		if r, ok := readRule(line); ok {
			if w, ok := r.words(); ok {
				if r.place != "" {
					w += ", " + r.place
				}
				out = append(out, "Always allow: "+w+".")
				continue
			}
		}
		out = append(out, "Always allow adds this rule: "+line+".")
	}
	return out
}

func alwaysLabel(scope []string) string {
	if len(scope) != 1 {
		return "Always allow"
	}
	r, ok := readRule(scope[0])
	what := strings.TrimSpace(scope[0])
	switch p, prefixed := r.prefix(); {
	case ok && r.every:
		what, _ = r.words()
	case ok && prefixed:
		what = p
	case ok:
		what = strings.TrimPrefix(r.content, "domain:")
	}
	if w := []rune(what); len(w) > 28 {
		what = string(w[:28]) + "..."
	}
	return "Always allow " + what
}

func kindWords(it *dc.AttentionItem) string {
	switch {
	case isPlan(it):
		return "asks you to approve a plan"
	case it.Kind != dc.AttentionApproval:
		return "asks a question"
	case isHeldEdit(it):
		return "asks to change a file"
	}
	tool, _ := toolOf(it)
	switch toolKinds[strings.ToLower(tool)] {
	case toolCommand:
		return "asks to run a command"
	case toolChange:
		return "asks to change a file"
	case toolRead:
		return "asks to read a file"
	case toolFetch:
		return "asks to open a web page"
	case toolSearch:
		return "asks to search the web"
	}
	return "asks for permission"
}

const onlyStart = "Only the start of the command is here."

// notAllShown ends a line about a dialog that did not show the whole request.
const notAllShown = " (not all shown)"

// ruleNames are the risk rules that the request matched. The mark that a line was
// cut short is not a rule.
func ruleNames(it *dc.AttentionItem) []string {
	return slices.DeleteFunc(slices.Clone(it.Risk), func(name string) bool { return name == risk.RuleCutShort })
}

// startOnly reports whether the app holds only the start of what an approval is
// about. It is false while the app still reads the request.
func startOnly(it *dc.AttentionItem, v *askView) bool {
	switch {
	case it.Kind != dc.AttentionApproval || !v.loaded && v.readErr == "":
		return false
	case v.held != nil && (v.held.Edit != nil || strings.TrimSpace(v.held.Target) != ""):
		return false
	case strings.HasSuffix(it.Summary, notAllShown):
		return true
	case v.prompt != nil && v.prompt.Found && promptText(v.prompt, false) != "":
		return false
	}
	return cutLine(it.Summary)
}

// cutLine reports whether a daemon left out the end of a line. It cuts a long one
// at a word.
func cutLine(line string) bool {
	return strings.HasSuffix(line, "…") || strings.HasSuffix(line, "...") && len([]rune(line)) > oneline.MaxMessage*2/3
}

// riskWords says why a request can do harm, one line for each reason.
func riskWords(it *dc.AttentionItem, v *askView) []string {
	held := v.held
	why := map[string]string{}
	for _, r := range risk.Builtin() {
		why[r.Name] = r.Why
	}
	if held != nil {
		for _, h := range held.Risk {
			why[h.Rule] = h.Why
		}
	}
	var out []string
	if startOnly(it, v) {
		out = append(out, onlyStart)
	}
	for _, name := range ruleNames(it) {
		words := why[name]
		switch {
		case words == "":
			words = "This matches the risk rule " + name
		case strings.HasPrefix(words, "the "):
			words = "T" + words[1:]
		default:
			words = "This " + words
		}
		out = append(out, words+".")
	}
	return out
}

func placeLine(r Row) string {
	if r.Agent == nil || r.Agent.Cwd == "" || r.Item == nil || r.Item.Kind != dc.AttentionApproval {
		return ""
	}
	dir := path.Base(path.Clean(r.Agent.Cwd))
	if r.Machine == "" {
		return "In " + dir + "."
	}
	return "In " + dir + " on " + r.Machine + "."
}
