package behavior

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

func (c *Collection) sortMatches() {
	n := len(c.matches)
	if n < 2 {
		return
	}
	src := c.matches
	for lo := 0; lo < n; lo += 16 {
		hi := min(lo+16, n)
		for i := lo + 1; i < hi; i++ {
			v := src[i]
			j := i
			for j > lo && src[j-1].Score < v.Score {
				src[j] = src[j-1]
				j--
			}
			src[j] = v
		}
	}
	if n <= 16 {
		return
	}
	if cap(c.scratch) < n {
		c.scratch = make([]Match, n)
	}
	buf := c.scratch[:n]
	for width := 16; width < n; width *= 2 {
		for lo := 0; lo < n; lo += 2 * width {
			mid := min(lo+width, n)
			hi := min(lo+2*width, n)
			if mid >= hi || src[mid-1].Score >= src[mid].Score {
				copy(buf[lo:hi], src[lo:hi])
				continue
			}
			l, r, k := lo, mid, lo
			for l < mid && r < hi {
				if src[l].Score >= src[r].Score {
					buf[k] = src[l]
					l++
				} else {
					buf[k] = src[r]
					r++
				}
				k++
			}
			for l < mid {
				buf[k] = src[l]
				l++
				k++
			}
			for r < hi {
				buf[k] = src[r]
				r++
				k++
			}
		}
		src, buf = buf, src
	}
	if &src[0] != &c.matches[0] {
		copy(c.matches, src)
	}
}

// Match is one item that matches the query, with its score. Positions gives
// the byte offsets of the matched characters in its label.
type Match struct {
	// Index is the item's index in the source.
	Index int
	// Score ranks matches: higher is better.
	Score      int
	start, end int
}

// Collection ranks items against a query by words: every word of the query
// must match the label as a subsequence, case folded. Matches at the start
// of the label and of words, and runs of matched characters, rank higher.
// With an empty query every item matches in source order.
//
// A warm Collection does not allocate: Filter reuses its buffers.
type Collection struct {
	query   string
	matches []Match
	scratch []Match
	pos     []int
	words   [8][2]int
	nwords  int
}

// Query is the query of the last Filter.
func (c *Collection) Query() string { return c.query }

// Matches is the ranked matches of the last Filter. Do not keep the slice
// past the next Filter.
func (c *Collection) Matches() []Match { return c.matches }

// Len is the number of matches.
func (c *Collection) Len() int { return len(c.matches) }

// At is match i.
func (c *Collection) At(i int) Match { return c.matches[i] }

// Positions is the byte offsets of the characters of m's label that match,
// in order. Do not keep the slice past the next Filter.
func (c *Collection) Positions(m Match) []int { return c.pos[m.start:m.end] }

// Filter ranks n items, whose labels label gives, against query.
func (c *Collection) Filter(query string, n int, label func(i int) string) {
	c.query = query
	c.matches = c.matches[:0]
	c.pos = c.pos[:0]
	c.split(query)
	for i := range n {
		start := len(c.pos)
		score, ok := c.score(label(i))
		if !ok {
			c.pos = c.pos[:start]
			continue
		}
		c.matches = append(c.matches, Match{Index: i, Score: score, start: start, end: len(c.pos)})
	}
	if c.nwords > 0 {
		c.sortMatches()
	}
}

// FilterFunc ranks n items with match, for a host that matches by its own
// words. match returns item i's score, pos with the byte offsets of the
// label's matched characters appended, and whether item i matches. With an
// empty query every item matches in source order, as in Filter.
func (c *Collection) FilterFunc(query string, n int, match func(i int, pos []int) (int, []int, bool)) {
	c.query = query
	c.matches = c.matches[:0]
	c.pos = c.pos[:0]
	c.split(query)
	for i := range n {
		start := len(c.pos)
		if c.nwords == 0 {
			c.matches = append(c.matches, Match{Index: i, start: start, end: start})
			continue
		}
		score, pos, ok := match(i, c.pos)
		if !ok {
			c.pos = pos[:start]
			continue
		}
		c.pos = pos
		c.matches = append(c.matches, Match{Index: i, Score: score, start: start, end: len(c.pos)})
	}
	if c.nwords > 0 {
		c.sortMatches()
	}
}

func (c *Collection) split(q string) {
	c.nwords = 0
	i := 0
	for i < len(q) && c.nwords < len(c.words) {
		for i < len(q) && q[i] == ' ' {
			i++
		}
		j := i
		for j < len(q) && q[j] != ' ' {
			j++
		}
		if j > i {
			c.words[c.nwords] = [2]int{i, j}
			c.nwords++
		}
		i = j
	}
}

const (
	scoreChar     = 16
	bonusFirst    = 24
	bonusBoundary = 16
	bonusRun      = 12
	penaltyGap    = 1
)

func (c *Collection) score(label string) (int, bool) {
	total := 0
	for w := range c.nwords {
		word := c.query[c.words[w][0]:c.words[w][1]]
		s, ok := c.word(label, word)
		if !ok {
			return 0, false
		}
		total += s
	}
	if c.nwords > 0 {
		total -= utf8.RuneCountInString(label) / 4
		c.sortPos()
	}
	return total, true
}

func (c *Collection) word(label, word string) (int, bool) {
	start := len(c.pos)
	best, bestAt := -1, 0
	first, fw := utf8.DecodeRuneInString(word)
	first = unicode.ToLower(first)
	for i := 0; i < len(label); {
		r, n := utf8.DecodeRuneInString(label[i:])
		if unicode.ToLower(r) == first {
			c.pos = c.pos[:start]
			if s, ok := c.from(label, i, word, fw); ok && s > best {
				best = s
				bestAt = i
			}
		}
		i += n
	}
	c.pos = c.pos[:start]
	if best < 0 {
		return 0, false
	}
	s, _ := c.from(label, bestAt, word, fw)
	return s, true
}

func (c *Collection) from(label string, at int, word string, fw int) (int, bool) {
	score := 0
	prev := -2
	wi := 0
	for i := at; i < len(label) && wi < len(word); {
		r, n := utf8.DecodeRuneInString(label[i:])
		q, qn := utf8.DecodeRuneInString(word[wi:])
		if unicode.ToLower(r) == unicode.ToLower(q) {
			score += scoreChar
			switch {
			case i == 0:
				score += bonusFirst
			case boundary(label, i):
				score += bonusBoundary
			}
			if prev >= 0 && prevRune(label, i) == prev {
				score += bonusRun
			} else if prev >= 0 {
				score -= penaltyGap * (i - prev)
			}
			c.pos = append(c.pos, i)
			prev = i
			wi += qn
		}
		i += n
	}
	_ = fw
	return score, wi == len(word)
}

func prevRune(s string, i int) int {
	_, n := utf8.DecodeLastRuneInString(s[:i])
	return i - n
}

func boundary(s string, i int) bool {
	p, _ := utf8.DecodeLastRuneInString(s[:i])
	r, _ := utf8.DecodeRuneInString(s[i:])
	switch {
	case p == ' ' || p == '-' || p == '_' || p == '/' || p == '.' || p == ':':
		return true
	case unicode.IsLower(p) && unicode.IsUpper(r):
		return true
	}
	return false
}

func (c *Collection) sortPos() {
	if len(c.matches) == 0 {
		slices.Sort(c.pos)
		return
	}
	last := c.matches[len(c.matches)-1].end
	p := c.pos[last:]
	slices.Sort(p)
	c.pos = append(c.pos[:last], slices.Compact(p)...)
}
