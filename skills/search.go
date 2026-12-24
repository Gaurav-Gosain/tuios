package skills

import (
	"slices"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// Section is one part of the skill under a heading, for help that answers
// a question offline.
type Section struct {
	// Topic is the name tuios --skill takes, "core" for SKILL.md.
	Topic string
	// Heading is the section's heading text, without the # marks.
	Heading string
	// Text is the section in Markdown, its heading first.
	Text string
}

type lowered struct{ head, body string }

var index struct {
	once sync.Once
	all  []Section
	low  []lowered
}

func sections() ([]Section, []lowered) {
	index.once.Do(func() {
		all := splitSections("core", Core())
		for _, t := range Topics() {
			all = append(all, splitSections(t.Name, t.Text)...)
		}
		low := make([]lowered, len(all))
		for i, s := range all {
			low[i] = lowered{strings.ToLower(s.Heading), strings.ToLower(s.Text)}
		}
		index.all, index.low = all, low
	})
	return index.all, index.low
}

func splitSections(topic, text string) []Section {
	var out []Section
	var cur []string
	heading := ""
	flush := func() {
		body := strings.TrimSpace(strings.Join(cur, "\n"))
		if body != "" && strings.ContainsRune(body, '\n') {
			out = append(out, Section{Topic: topic, Heading: heading, Text: body})
		}
		cur = cur[:0]
	}
	fence := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
		}
		if !fence {
			if h, ok := headingOf(line); ok {
				flush()
				heading = h
			}
		}
		cur = append(cur, line)
	}
	flush()
	return out
}

func headingOf(line string) (string, bool) {
	for _, p := range []string{"# ", "## ", "### "} {
		if h, ok := strings.CutPrefix(line, p); ok {
			return strings.TrimSpace(h), true
		}
	}
	return "", false
}

func stopWord(w string) bool {
	switch w {
	case "a", "an", "and", "are", "can", "do", "does", "for", "from", "how", "i", "in", "is", "it",
		"me", "my", "of", "on", "or", "the", "to", "what", "when", "where", "which", "why", "with",
		"you", "tuios":
		return true
	}
	return false
}

func alsoWord(w string) string {
	switch w {
	case "mail":
		return "message"
	case "message":
		return "mail"
	case "pane":
		return "window"
	case "window":
		return "pane"
	case "kill":
		return "close"
	case "quit", "exit":
		return "detach"
	case "shortcut", "keybinding":
		return "key"
	}
	return ""
}

// Terms splits a question into the words Search matches: lower case,
// without short words and words such as "how" and "the".
func Terms(query string) []string {
	var out []string
	for w := range strings.FieldsFuncSeq(strings.ToLower(query), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) {
		w = strings.Trim(w, "-_")
		if len(w) < 2 || stopWord(w) {
			continue
		}
		if len(w) > 4 {
			w = strings.TrimSuffix(w, "s")
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// Search returns at most n sections that match query, best first. A section
// matches when it has at least half the words of the query. A word in the
// heading or the topic name counts more than a word in the text.
func Search(query string, n int) []Section {
	terms := Terms(query)
	if len(terms) == 0 || n <= 0 {
		return nil
	}
	need := (len(terms) + 1) / 2
	type hit struct {
		i, found, score int
	}
	var hits []hit
	all, low := sections()
	for i, lw := range low {
		s, head, body := all[i], lw.head, lw.body
		found, score := 0, 0
		for _, t := range terms {
			c := min(strings.Count(body, t), 6)
			inHead := strings.Contains(head, t)
			if alt := alsoWord(t); alt != "" {
				c = max(c, min(strings.Count(body, alt), 6))
				inHead = inHead || strings.Contains(head, alt)
			}
			inTopic := s.Topic == t
			if c == 0 && !inTopic {
				continue
			}
			found++
			score += c
			if inHead {
				score += 12
			}
			if inTopic {
				score += 8
			}
		}
		if found >= need {
			hits = append(hits, hit{i, found, score})
		}
	}
	sortx.SortStableFunc(hits, func(a, b hit) int {
		if a.found != b.found {
			return b.found - a.found
		}
		return b.score - a.score
	})
	out := make([]Section, 0, min(n, len(hits)))
	for _, h := range hits[:min(n, len(hits))] {
		out = append(out, all[h.i])
	}
	return out
}
