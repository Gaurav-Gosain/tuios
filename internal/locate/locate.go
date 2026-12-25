// Package locate reads file locations out of the output of a command: the
// file:line[:col] lines that grep -n, rg --vimgrep, go vet, go test, tsc,
// eslint and cargo print. tuios locate shows them in a picker that opens the
// file at the line.
//
// A Parser reads one line at a time, in order, because two of those tools
// split a location over lines: eslint's stylish format prints the file once
// and its problems under it, and cargo prints the message on the line above
// the arrow that names the file.
package locate

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Hit is one location.
type Hit struct {
	// Path is the file as the output names it: relative paths stay relative.
	Path string
	// Line is 1 or more. Col is 0 when the output names no column.
	Line, Col int
	// Text is the rest of the line: the matched text or the message.
	Text string
}

// Key is what makes two hits the same location.
func (h Hit) Key() string {
	return h.Path + ":" + strconv.Itoa(h.Line) + ":" + strconv.Itoa(h.Col)
}

// MaxLine is the longest line a Parser reads. A longer line is minified code
// or a data dump, never a location worth a row.
const MaxLine = 4096

// Parser reads locations line by line. The zero value is ready.
type Parser struct {
	file string
	msg  string
}

// Feed reads one line of output, with or without its newline, and returns the
// location it names.
func (p *Parser) Feed(line string) (Hit, bool) {
	if len(line) > MaxLine {
		return Hit{}, false
	}
	line = strings.TrimRight(line, "\r\n")
	if strings.IndexByte(line, 0x1b) >= 0 {
		line = ansi.Strip(line)
	}
	trimmed := strings.TrimLeft(line, " \t")
	if trimmed == "" {
		p.file = ""
		return Hit{}, false
	}
	if isCargoMessage(trimmed) {
		p.msg = trimmed
		return Hit{}, false
	}
	if h, ok := python(trimmed); ok {
		return h, true
	}
	rest, arrow := strings.CutPrefix(trimmed, "--> ")
	if !arrow {
		rest = strings.TrimPrefix(rest, "vet: ")
	}
	if h, ok := parseLocation(rest); ok {
		if arrow && h.Text == "" {
			h.Text = p.msg
		}
		return h, true
	}
	if p.file != "" {
		if h, ok := underFile(trimmed); ok {
			h.Path = p.file
			return h, true
		}
	}
	if trimmed == line && looksLikeFile(trimmed) {
		p.file = trimmed
	}
	return Hit{}, false
}

// Parse reads every line of out and returns its locations, each once.
func Parse(out string) []Hit {
	var p Parser
	var hits []Hit
	seen := map[string]bool{}
	for line := range strings.Lines(out) {
		if h, ok := p.Feed(line); ok && !seen[h.Key()] {
			seen[h.Key()] = true
			hits = append(hits, h)
		}
	}
	return hits
}

func isCargoMessage(s string) bool {
	for _, word := range []string{"error", "warning"} {
		rest, ok := strings.CutPrefix(s, word)
		if !ok {
			continue
		}
		if strings.HasPrefix(rest, "[") {
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return false
			}
			rest = rest[end+1:]
		}
		return strings.HasPrefix(rest, ": ")
	}
	return false
}

func parseLocation(s string) (Hit, bool) {
	start := 0
	if len(s) > 2 && s[1] == ':' && isLetter(s[0]) && (s[2] == '\\' || s[2] == '/') {
		start = 2
	}
	end := start
	for end < len(s) {
		c := s[end]
		if c == ':' || c == ' ' || c == '\t' {
			break
		}
		if c == '(' {
			if h, ok := parenLocation(s, end); ok {
				return h, true
			}
		}
		end++
	}
	if end == len(s) || end == 0 || s[end] == ' ' || s[end] == '\t' {
		return Hit{}, false
	}
	path := s[:end]
	if !plausiblePath(path) {
		return Hit{}, false
	}
	h := Hit{Path: path}
	rest := s[end:]
	l, after := digits(rest[1:])
	var ok bool
	if h.Line, ok = number(l); !ok {
		return Hit{}, false
	}
	if strings.HasPrefix(after, ":") {
		// A grep match can itself start with digits, as in a date.
		if c, more := digits(after[1:]); c != "" && (more == "" || more[0] == ':' || more[0] == ' ' || more[0] == '\t') {
			h.Col, _ = number(c)
			after = more
		}
	}
	if after != "" && after[0] != ':' && after[0] != ' ' && after[0] != '\t' {
		return Hit{}, false
	}
	h.Text = text(after)
	return h, true
}

func parenLocation(s string, open int) (Hit, bool) {
	path := s[:open]
	inner, after, ok := strings.Cut(s[open+1:], ")")
	if !ok || !strings.HasPrefix(after, ":") || !plausiblePath(path) {
		return Hit{}, false
	}
	l, c, _ := strings.Cut(inner, ",")
	line, okL := number(l)
	col, okC := number(c)
	if !okL || !okC {
		return Hit{}, false
	}
	return Hit{Path: path, Line: line, Col: col, Text: text(after)}, true
}

func underFile(s string) (Hit, bool) {
	l, after := digits(s)
	if l == "" || after == "" || (after[0] != ':' && after[0] != '-') {
		return Hit{}, false
	}
	h := Hit{}
	var ok bool
	if h.Line, ok = number(l); !ok {
		return Hit{}, false
	}
	after = after[1:]
	if c, more := digits(after); c != "" && (more == "" || more[0] == ':' || more[0] == ' ' || more[0] == '\t') {
		h.Col, _ = number(c)
		after = strings.TrimPrefix(more, ":")
		h.Text = strings.Join(strings.Fields(after), " ")
		return h, true
	}
	h.Text = strings.TrimSpace(after)
	return h, true
}

func python(s string) (Hit, bool) {
	rest, ok := strings.CutPrefix(s, "File \"")
	if !ok {
		return Hit{}, false
	}
	path, rest, ok := strings.Cut(rest, "\"")
	if !ok || path == "" || strings.HasPrefix(path, "<") {
		return Hit{}, false
	}
	rest, ok = strings.CutPrefix(rest, ", line ")
	if !ok {
		return Hit{}, false
	}
	l, after := digits(rest)
	n, ok := number(l)
	if !ok {
		return Hit{}, false
	}
	return Hit{Path: path, Line: n, Text: strings.TrimPrefix(after, ", ")}, true
}

func looksLikeFile(s string) bool {
	if strings.ContainsAny(s, " \t:") && !(len(s) > 2 && s[1] == ':') {
		return false
	}
	return plausiblePath(s) && filepath.Ext(s) != ""
}

func plausiblePath(p string) bool {
	if p == "" || len(p) > 1024 {
		return false
	}
	letter := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c < 0x20 || c == 0x7f || c == '"' || c == '\'' || c == '<' || c == '>' || c == '|' || c == '*' || c == '?' {
			return false
		}
		if isLetter(c) {
			letter = true
		}
	}
	return letter
}

func digits(s string) (num, rest string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i], s[i:]
}

func number(s string) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0
}

func text(s string) string {
	s = strings.TrimLeft(s, ": \t")
	s = strings.TrimPrefix(s, "- ")
	return strings.TrimSpace(s)
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
