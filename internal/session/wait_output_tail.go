package session

import (
	"regexp/syntax"
	"strings"
	"time"

	"tuios.dev/vt"
)

const outputSpace = " \t\n\v\f\r"

type outputTail struct {
	partial bool
	spaces  int

	term      vt.Terminal
	epoch     uint64
	resizes   int64
	next      int64
	carry     string
	carryRows int64
	wholeAt   time.Time
}

const outputTailWhole = 30 * time.Second

func (t *outputTail) forget() { t.term = nil }

type scrollbackTailTexter interface {
	AppendScrollbackTextFrom(buf *strings.Builder, from int)
}

func newOutputTail(pattern string) *outputTail {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return &outputTail{}
	}
	spaces, ok := lineCrossings(re)
	if !ok {
		return &outputTail{}
	}
	return &outputTail{partial: true, spaces: spaces}
}

const maxLineCrossings = 64

func lineCrossings(re *syntax.Regexp) (int, bool) {
	if onlySpace(re) {
		if crossesLine(re) {
			return 1, true
		}
		return 0, true
	}
	switch re.Op {
	case syntax.OpBeginText, syntax.OpAnyChar:
		return 0, false
	case syntax.OpLiteral:
		n := 0
		for _, r := range re.Rune {
			if r == '\n' {
				n++
			}
		}
		return n, n <= maxLineCrossings
	case syntax.OpCharClass:
		return 0, !crossesLine(re)
	}
	n := 0
	for _, sub := range re.Sub {
		k, ok := lineCrossings(sub)
		if !ok {
			return 0, false
		}
		n += k
	}
	if n == 0 {
		return 0, true
	}
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus:
		return 0, false
	case syntax.OpRepeat:
		if re.Max < 0 {
			return 0, false
		}
		n *= re.Max
	}
	return n, n <= maxLineCrossings
}

func onlySpace(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			if !strings.ContainsRune(outputSpace, r) {
				return false
			}
		}
		return true
	case syntax.OpCharClass:
		for i := 0; i+1 < len(re.Rune); i += 2 {
			for r := re.Rune[i]; r <= re.Rune[i+1]; r++ {
				if !strings.ContainsRune(outputSpace, r) {
					return false
				}
			}
		}
		return true
	case syntax.OpCapture, syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat, syntax.OpConcat, syntax.OpAlternate:
		for _, sub := range re.Sub {
			if !onlySpace(sub) {
				return false
			}
		}
		return true
	}
	return false
}

func crossesLine(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			if r == '\n' {
				return true
			}
		}
	case syntax.OpCharClass:
		for i := 0; i+1 < len(re.Rune); i += 2 {
			if re.Rune[i] <= '\n' && '\n' <= re.Rune[i+1] {
				return true
			}
		}
	}
	for _, sub := range re.Sub {
		if crossesLine(sub) {
			return true
		}
	}
	return false
}

func (p *PTY) capturePlainTail(t *outputTail) (content string, state captureState, held time.Duration) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	start := time.Now()
	content, state = t.read(p), p.captureStateLocked()
	return content, state, time.Since(start)
}

func (t *outputTail) read(p *PTY) string {
	texter, ok := p.terminal.(scrollbackTailTexter)
	if !ok || !t.partial {
		return p.captureContent(true, false)
	}
	base, numbered := p.terminal.ScrollbackBase()
	if !numbered {
		return p.captureContent(true, false)
	}
	epoch, end := p.terminal.ScrollbackEpoch(), base+int64(p.terminal.ScrollbackLen())
	from, carry := t.next, t.carry
	if t.term != p.terminal || epoch != t.epoch || p.vtResizes != t.resizes || end < t.next || base > t.next-t.carryRows || time.Since(t.wholeAt) >= outputTailWhole {
		from, carry, t.wholeAt = base, "", time.Now()
	}
	var sb strings.Builder
	sb.WriteString(carry)
	texter.AppendScrollbackTextFrom(&sb, int(from-base))
	history := sb.Len()
	sb.WriteString(p.terminal.String())
	content := sb.String()
	t.term, t.epoch, t.resizes, t.next = p.terminal, epoch, p.vtResizes, end
	t.carry, t.carryRows = lastTextLines(vt.StripSixelMarkers(content[:history]), t.spaces)
	return vt.StripSixelMarkers(content)
}

func lastTextLines(text string, n int) (string, int64) {
	if n == 0 {
		return "", 0
	}
	cut, rows := len(text), int64(0)
	for cut > 0 {
		start := strings.LastIndexByte(text[:cut-1], '\n') + 1
		if strings.Trim(text[start:cut], outputSpace) != "" {
			if n == 0 {
				break
			}
			n--
		}
		cut = start
		rows++
	}
	return strings.Clone(text[cut:]), rows
}
