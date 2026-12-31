package editor

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"tuios.dev/tml"
)

func lazyRE(pattern string) func() *regexp.Regexp {
	var once sync.Once
	var re *regexp.Regexp
	return func() *regexp.Regexp {
		once.Do(func() { re = regexp.MustCompile(pattern) })
		return re
	}
}

var (
	pathStart = lazyRE(`(?i)(^|[^\p{L}\p{N}/\\<.~#?&])((?:file:/+|~[\p{L}\p{N}_-]*/|\.{1,2}/|/)[\p{L}\p{N}_.@%+$-]|[a-z]:[\\/]{1,2}[^\s/]|\\\\[^\s\\])`)
	homePath  = lazyRE(`(?i)(?:^|[^\p{L}\p{N}.])/(?:home|users|volumes|mnt|media|root)/[^\s'"]|\b[a-z]:\\|(?:^|\W)~/\w`)
	fileWord  = lazyRE(`(?i)(^|[\s"'(>;=,:])([\p{L}\p{N}_.@%+-][\p{L}\p{N}_.@%+/-]*\.(?:csv|tsv|xlsx?|pdf|json|docx?|txt|md|png|jpe?g|gif|svg|webp|heic|zip|gz|tar|7z|db|sqlite3?|key|pem|p12|env|ya?ml|toml|ini|conf|cfg|xml|html?|log|sql|pptx?|numbers|pages|ods|odt|rtf|mp[34]|mov|wav|sh|bash|py|js|ts|rb|go|ps1|bat|exe|tml|eml|vcf|ics|bak|kdbx))\b`)
	pathFile  = lazyRE(`(?i)\.(?:csv|tsv|xlsx?|pdf|json|docx?|txt|md|png|jpe?g|gif|svg|webp|heic|zip|gz|tar|7z|db|sqlite3?|key|pem|p12|env|ya?ml|toml|ini|conf|cfg|xml|html?|log|sql|pptx?|numbers|pages|ods|odt|rtf|mp[34]|mov|wav|sh|bash|py|js|ts|rb|go|ps1|bat|exe|tml|eml|vcf|ics|bak|kdbx)\b`)
	perTime   = lazyRE(`(?i)^/(s|sec|second|min|minute|h|hour|day|night|week|month|year|person|piece|cup|kg|g|l|km|mi)$`)
	names     = lazyRE(`^(state|item|event|form|row|value)\.`)
	jsonWords = lazyRE(`"(?:[^"\\]|\\.)*"`)
	nameWords = lazyRE(`[\p{L}_][\p{L}\p{N}_]*`)
)

func findPath(s string) (from, to int, ok bool) {
	at := 0
	for {
		m := pathStart().FindStringSubmatchIndex(s[at:])
		if m == nil {
			return 0, 0, false
		}
		from = at + m[4]
		word := s[from:]
		if i := strings.IndexFunc(word, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",;!?)\"'<", r) }); i >= 0 {
			word = word[:i]
		}
		if !perTime().MatchString(strings.TrimRight(word, ".")) {
			return from, from + pathEnd(s[from:]), true
		}
		at = from + 1
	}
}

func pathEnd(s string) int {
	if i := strings.IndexAny(s, "\n\"<>{}|"); i >= 0 {
		s = s[:i]
	}
	if m := pathFile().FindStringIndex(s); m != nil {
		return m[1]
	}
	last := 0
	for i := 1; i < len(s); i++ {
		if (s[i] == '/' || s[i] == '\\') && s[i-1] != ' ' {
			last = i + 1
		}
	}
	for i, r := range s {
		if i < last || !strings.ContainsRune(",;.!?)", r) {
			continue
		}
		if next, _ := utf8.DecodeRuneInString(s[i+1:]); i+1 == len(s) || unicode.IsSpace(next) || strings.ContainsRune(",;.!?)'", next) {
			return i
		}
	}
	return len(strings.TrimRight(s, " '"))
}

func hideFiles(s string, stand func(string) string) string {
	var b strings.Builder
	for {
		from, to, ok := findPath(s)
		if !ok {
			break
		}
		b.WriteString(hideNames(s[:from], stand))
		b.WriteString(stand(s[from:to]))
		s = s[to:]
	}
	b.WriteString(hideNames(s, stand))
	return b.String()
}

func hideNames(s string, stand func(string) string) string {
	fw := fileWord()
	return fw.ReplaceAllStringFunc(s, func(m string) string {
		parts := fw.FindStringSubmatch(m)
		if names().MatchString(parts[2]) {
			return m
		}
		return parts[1] + stand(parts[2])
	})
}

type cleaner struct{ known []string }

func cleanerFor(root *tml.Node) cleaner {
	var c cleaner
	root.Walk(func(n *tml.Node, _ string) bool {
		for _, name := range []string{"file", "src", "href"} {
			at := strings.TrimPrefix(n.AttrString(name), "file:")
			if at == "" || strings.HasPrefix(at, "data:") || strings.Contains(at, "://") {
				continue
			}
			c.known = append(c.known, at)
			if base := baseName(at); len(base) > 3 {
				c.known = append(c.known, base)
			}
		}
		return true
	})
	slices.SortFunc(c.known, func(a, b string) int { return len(b) - len(a) })
	return c
}

func (c cleaner) words(s string) string {
	for _, k := range c.known {
		s = strings.ReplaceAll(s, k, "a file")
	}
	return hideFiles(s, func(string) string { return "a file" })
}

func (c cleaner) json(raw string) string {
	return jsonWords().ReplaceAllStringFunc(raw, func(q string) string {
		var s string
		if json.Unmarshal([]byte(q), &s) != nil {
			return q
		}
		if now := c.words(s); now != s {
			return string(jsonText(now))
		}
		return q
	})
}

func (c cleaner) live(s string, expr bool) string {
	var b strings.Builder
	for s != "" {
		if !expr {
			i := braceAt(s)
			b.WriteString(c.words(s[:i]))
			s = s[i:]
		}
		end := len(s)
		if !expr {
			end = braceEnd(s)
		}
		b.WriteString(quotedWords().ReplaceAllStringFunc(s[:end], func(q string) string {
			was := unquote(q[1 : len(q)-1])
			if now := c.words(was); now != was {
				return inQuotes(now)
			}
			return q
		}))
		s = s[end:]
	}
	return b.String()
}

func braceAt(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '{' {
			if i+1 < len(s) && s[i+1] == '{' {
				i++
				continue
			}
			return i
		}
	}
	return len(s)
}

func braceEnd(s string) int {
	deep, quote := 0, byte(0)
	for i := 0; i < len(s); i++ {
		switch b := s[i]; {
		case quote != 0 && b == '\\':
			i++
		case quote != 0:
			if b == quote {
				quote = 0
			}
		case b == '\'' || b == '"':
			quote = b
		case b == '{':
			deep++
		case b == '}':
			if deep--; deep == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}

func isJSON(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && (s[0] == '[' || s[0] == '{') && json.Valid([]byte(s))
}

func (c cleaner) clean(root *tml.Node) *tml.Node {
	root = root.Clone()
	root.Walk(func(n *tml.Node, _ string) bool {
		if n.IsText() {
			n.Text = c.live(n.Text, false)
			return true
		}
		for i, a := range n.Attrs {
			v := &n.Attrs[i].Value
			switch {
			case a.Name == "href" || a.Name == "src":
			case v.Kind == tml.KindArray || v.Kind == tml.KindObject:
				v.Raw = json.RawMessage(c.json(string(v.Raw)))
			case v.Kind != tml.KindString:
			case isJSON(v.Str):
				v.Str = c.json(v.Str)
			default:
				v.Str = c.live(v.Str, strings.HasPrefix(a.Name, "on-"))
			}
		}
		return true
	})
	return root
}

func (c cleaner) left(root *tml.Node) string {
	found := ""
	look := func(s string, words bool) {
		if found != "" {
			return
		}
		if at, to, ok := findPath(s); ok && words {
			found = s[at:to]
		} else if m := homePath().FindStringIndex(s); m != nil {
			found = s[m[0]:]
		}
		for _, k := range c.known {
			if strings.Contains(s, k) {
				found = k
			}
		}
	}
	root.Walk(func(n *tml.Node, _ string) bool {
		look(n.Text, !isLive(n.Text))
		for _, a := range n.Attrs {
			v := a.Value.Text()
			switch {
			case strings.HasPrefix(v, "data:"):
			case isJSON(v):
				for _, q := range jsonWords().FindAllString(v, -1) {
					var s string
					_ = json.Unmarshal([]byte(q), &s)
					look(s, true)
				}
			default:
				look(v, !isLive(v) && !strings.HasPrefix(a.Name, "on-"))
			}
		}
		return found == ""
	})
	return found
}
