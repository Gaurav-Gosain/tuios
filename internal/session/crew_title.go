package session

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CrewTaskTitle turns a file instruction into a label without opening the file.
func CrewTaskTitle(prompt string) string {
	rest, ok := strings.CutPrefix(strings.TrimSpace(prompt), "Read ")
	if !ok || rest == "" {
		return prompt
	}
	delim := " "
	if rest[0] == '"' || rest[0] == '\'' || rest[0] == '`' {
		delim, rest = rest[:1], rest[1:]
	}
	file, _, closed := strings.Cut(rest, delim)
	if !strings.Contains(file, "/") {
		return prompt
	}
	name, ok := strings.CutSuffix(path.Base(file), ".md")
	if !ok {
		if strings.Contains(file, "/briefs/") && !closed {
			return "Read the brief"
		}
		return prompt
	}
	if version, task, ok := strings.Cut(name, "-"); ok && len(version) > 1 && version[0] == 'v' && strings.Trim(version[1:], "0123456789.") == "" {
		name = task
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || unicode.IsSpace(r) })
	if len(words) == 0 {
		return "Read the brief"
	}
	title := strings.Join(words, " ")
	first, n := utf8.DecodeRuneInString(title)
	return string(unicode.ToUpper(first)) + title[n:]
}
