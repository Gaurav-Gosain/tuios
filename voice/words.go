package voice

import (
	"regexp"
	"strings"
)

// Tools contains familiar development terms for English dictation.
const Tools = "tuios goroutine git rebase GitHub Docker Kubernetes npm pytest curl Vim Python JSON YAML Redis Linux Android"

var (
	namePattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{1,47}(/[A-Za-z0-9_.-]+)*$`)
	mixed        = regexp.MustCompile(`[a-z][A-Z]|[_.\-/]`)
	tokenPattern = regexp.MustCompile(`[\pL\pN_./-]+`)
	cue          = regexp.MustCompile(`(?i)\b(open|run|rename|file|branch|session|agent|function|method|field|call|flag|import|git|code|diff|test|type|variable|identifier|package|caller|references|parser|value|error|log|review|commit|edit|ask|tell|debug|cache|build|script|command|handler|key|return|fix|check|github|binary|linux|android|changed|rebuild|benchmark|calls|settings|installer|tests|panic|config)\b`)
	pathCue      = regexp.MustCompile(`(?i)\b(under|path|files?|folder|directory|in|from|into|to|on|open|search|move|list|test|check|run|edit|use)\b`)
	nameCue      = regexp.MustCompile(`(?i)\b(agent|session|branch|function|identifier|variable|method|field|flag|rename|file|type|ask|tell|key)\b`)
	gitVerb      = regexp.MustCompile(`^(git|get)(r[aei]base|status|diff|commit|log|fetch|push|pull|checkout|merge|add|clone)$`)
	sounds       = strings.NewReplacer("ph", "f", "ck", "k", "qu", "k", "c", "k", "g", "k", "z", "s", "y", "i", "ee", "i", "oo", "u")
)

// Vocabulary is a bounded index of local names. Build it once per recording.
type Vocabulary struct {
	exact, phonetic map[string]string
}

// Part retains the original text of a proposed change. An empty Suggestion means no change.
type Part struct {
	Heard, Suggestion string
}

func addKey(m map[string]string, key, name string) {
	if old, ok := m[key]; ok && old != name {
		m[key] = ""
	} else {
		m[key] = name
	}
}

func keyFor(name string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '_', '-', '/':
			return -1
		}
		return r
	}, strings.ToLower(name))
}

func validName(name string) bool {
	return len(name) <= 64 && namePattern.MatchString(name) && !strings.Contains(name, "..")
}

// NewVocabulary indexes file names, identifiers, branches, agents and sessions.
func NewVocabulary(names ...string) Vocabulary {
	v := Vocabulary{map[string]string{}, map[string]string{}}
	for _, name := range append(strings.Fields(Tools), names...) {
		if len(v.exact) >= 256 {
			break
		}
		if !validName(name) {
			continue
		}
		k := keyFor(name)
		addKey(v.exact, k, name)
		if len(k) >= 5 {
			addKey(v.phonetic, sounds.Replace(k), name)
		}
	}
	return v
}

type contextWords struct {
	code, path, name, punctuation bool
}

type token struct {
	start, end int
	lower      string
}

func tokens(s string) []token {
	var out []token
	for _, pos := range tokenPattern.FindAllStringIndex(s, -1) {
		w := strings.Trim(s[pos[0]:pos[1]], ".")
		if w == "" {
			continue
		}
		i := pos[0] + strings.Index(s[pos[0]:pos[1]], w)
		out = append(out, token{i, i + len(w), strings.ToLower(w)})
	}
	return out
}

func joinedWords(s string, words []token) string {
	var joined strings.Builder
	for i, w := range words {
		if i > 0 {
			gap := s[words[i-1].end:w.start]
			if gap != " " && !(gap == ", " && words[i-1].lower == "dash" && w.lower == "dash") {
				return ""
			}
		}
		joined.WriteString(w.lower)
	}
	return joined.String()
}

func (c contextWords) syntax(words []token, raw string) string {
	if c.punctuation && raw == "newline" && len(words) == 2 {
		return "\n"
	}
	if len(words) == 3 && words[0].lower == "dash" && words[1].lower == "dash" && validName(words[2].lower) {
		return "--" + words[2].lower
	}
	if words[0].lower == "slash" && len(words)%2 == 0 && (c.path || len(words) >= 4) {
		var b strings.Builder
		for i := 0; i < len(words); i += 2 {
			if words[i].lower != "slash" || !validName(words[i+1].lower) {
				return ""
			}
			b.WriteString("/" + words[i+1].lower)
		}
		return b.String()
	}
	return ""
}

func toolName(raw string, words []token, code bool) string {
	if p := gitVerb.FindStringSubmatch(raw); p != nil {
		verb := p[2]
		if strings.HasSuffix(verb, "base") {
			verb = "rebase"
		}
		if (p[1] == "git" || code && verb == "rebase") && (len(words) != 2 || words[0].lower != "git" || words[1].lower != verb) {
			return "git " + verb
		}
		return ""
	}
	switch raw {
	case "2eos", "2ios", "tuioes", "tooeeohess", "twoeeohess", "twoeos", "tooeos", "twoios", "tooios":
		if code {
			return "tuios"
		}
	case "goroutine", "gorotine":
		if (raw != "goroutine" || len(words) > 1) && code {
			return "goroutine"
		}
	case "yaml", "yamel":
		if code && len(words) > 1 {
			return "YAML"
		}
	}
	return ""
}

func (v Vocabulary) match(s string, words []token, c contextWords) string {
	raw := joinedWords(s, words)
	if raw == "" || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "-") {
		return ""
	}
	if text := c.syntax(words, raw); text != "" {
		return text
	}
	if name := toolName(raw, words, c.code); name != "" {
		return name
	}
	camel := strings.HasPrefix(raw, "camelcase") && len(words) >= 3
	if camel {
		raw = strings.TrimPrefix(raw, "camelcase")
	}
	k := keyFor(raw)
	if _, exists := v.exact[k]; !exists && len(words) > 2 {
		for i, w := range words {
			if w.lower == "dot" && i > 0 && i < len(words)-1 {
				k = keyFor(strings.Replace(raw, "dot", ".", 1))
				break
			}
		}
	}
	if strings.Contains(k, ".") && len(words) == 1 && !strings.ContainsAny(raw, "_-/") {
		for _, prefix := range []string{"open", "in", "on", "to", "from"} {
			if suffix, ok := strings.CutPrefix(k, prefix); ok && v.exact[k] == "" {
				if file := v.exact[suffix]; strings.Contains(file, ".") && strings.HasPrefix(raw, prefix) {
					return s[words[0].start:words[0].start+len(prefix)] + " " + file
				}
			}
		}
	}
	name, exists := v.exact[k]
	if !exists && (c.code || strings.Contains(k, ".")) {
		name = v.phonetic[sounds.Replace(k)]
	}
	if name == "" {
		return ""
	}
	if strings.Contains(name, ".") && strings.Contains(k, ".") {
		return name
	}
	if camel && mixed.MatchString(name) {
		return name
	}
	if !c.code || strings.ContainsAny(name, "_-/") && !c.name {
		return ""
	}
	if len(words) == 1 {
		if exists && mixed.MatchString(name) && strings.EqualFold(raw, name) {
			return name
		}
		if !exists && c.name && len(k) >= 6 && strings.ContainsAny(name, "_-") {
			return name
		}
		return ""
	}
	if mixed.MatchString(name) || !exists && len(k) >= 5 || len(k) >= 6 && strings.ToLower(name) != name {
		return name
	}
	return ""
}

// Correct finds non-overlapping suggestions in a final English transcript.
// The parts preserve every original byte, including spaces and punctuation.
func (v Vocabulary) Correct(s string, punctuation bool) []Part {
	ws := tokens(s)
	c := contextWords{
		code:        cue.MatchString(s) || strings.Contains(strings.ToLower(s), "the go routine"),
		name:        nameCue.MatchString(s),
		path:        pathCue.MatchString(s),
		punctuation: punctuation,
	}
	start := 0
	var parts []Part
	for i := 0; i < len(ws); i++ {
		for j := min(i+6, len(ws)); j > i; j-- {
			lo, hi := ws[i].start, ws[j-1].end
			if hi-lo > 96 {
				continue
			}
			suggestion := v.match(s, ws[i:j], c)
			if suggestion == "" {
				continue
			}
			if suggestion == "\n" {
				if i == 0 || j == len(ws) {
					continue
				}
				for lo > start && (s[lo-1] == ' ' || s[lo-1] == ',') {
					lo--
				}
				for hi < len(s) && (s[hi] == ' ' || s[hi] == ',') {
					hi++
				}
			}
			if suggestion != s[lo:hi] {
				if start < lo {
					parts = append(parts, Part{Heard: s[start:lo]})
				}
				parts = append(parts, Part{Heard: s[lo:hi], Suggestion: suggestion})
				start = hi
			}
			i = j - 1
			break
		}
	}
	if start < len(s) {
		parts = append(parts, Part{Heard: s[start:]})
	}
	return parts
}
