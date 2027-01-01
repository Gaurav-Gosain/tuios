package session

import (
	"bytes"
	"regexp"
	"regexp/syntax"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

type newOutput struct {
	re    *regexp.Regexp
	carry []byte
	keep  int

	from    int
	wholeAt time.Time
	lines   int
	reach   int
}

const (
	newOutputReach  = 1024
	newOutputMargin = 8
)

func newNewOutput(re *regexp.Regexp) *newOutput {
	n := &newOutput{re: re, keep: newOutputCarry, lines: -1, reach: -1}
	parsed, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return n
	}
	if size, ok := longestMatch(parsed); ok {
		n.reach = size + newOutputMargin
	}
	if tail := newOutputTail(re.String()); tail.partial {
		n.lines = tail.spaces + 1
	}
	return n
}

func (n *newOutput) forget() { n.from = 0 }

func (n *newOutput) match(data []byte) bool {
	n.carry = append(n.carry, data...)
	if n.from > 0 && time.Since(n.wholeAt) >= outputTailWhole {
		n.from = 0
	}
	if n.from == 0 {
		n.wholeAt = time.Now()
	}
	end := n.carry[n.from:]
	text := newOutputText(end)
	if n.re.MatchString(text) && (n.from == 0 || n.re.MatchString(newOutputText(n.carry))) {
		return true
	}
	n.from += n.settled(end, text)
	if cut := len(n.carry) - n.keep; cut > 0 {
		if i := bytes.IndexByte(n.carry[cut:], '\n'); i >= 0 {
			cut += i + 1
		}
		n.carry = append(n.carry[:0], n.carry[cut:]...)
		n.from = max(n.from-cut, 0)
	}
	return false
}

func (n *newOutput) settled(end []byte, text string) int {
	best := 0
	if n.lines >= 0 {
		best = n.settledLines(end, text)
	}
	if n.reach < 0 {
		return best
	}
	for size := 2 * n.reach; size < len(end)-best; size *= 2 {
		at := len(end) - size
		for at > 0 && !utf8.RuneStart(end[at]) {
			at--
		}
		if len(newOutputText(end[at:])) >= n.reach && outsideSequence(end[:at]) {
			return at
		}
	}
	return best
}

func (n *newOutput) settledLines(end []byte, text string) int {
	kept, _ := lastTextLines(text, n.lines)
	at := len(end)
	for range strings.Count(kept, "\n") + 1 {
		if at = bytes.LastIndexByte(end[:at], '\n'); at < 0 {
			return 0
		}
	}
	at++
	if newOutputText(end[at:]) != kept {
		return 0
	}
	return at
}

func newOutputText(raw []byte) string {
	return strings.ReplaceAll(ansi.Strip(string(raw)), "\r\n", "\n")
}

func outsideSequence(raw []byte) bool {
	return len(ansi.Strip(string(raw)+"x")) > len(ansi.Strip(string(raw)))
}

func longestMatch(re *syntax.Regexp) (int, bool) {
	size := 0
	switch re.Op {
	case syntax.OpBeginText:
		return 0, false
	case syntax.OpLiteral:
		size = len(re.Rune) * utf8.UTFMax
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		size = utf8.UTFMax
	}
	for _, sub := range re.Sub {
		k, ok := longestMatch(sub)
		if !ok {
			return 0, false
		}
		if re.Op == syntax.OpAlternate {
			size = max(size, k)
		} else {
			size += k
		}
	}
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus:
		return 0, size == 0
	case syntax.OpRepeat:
		if re.Max < 0 {
			return 0, size == 0
		}
		size *= re.Max
	}
	return size, size <= newOutputReach
}
