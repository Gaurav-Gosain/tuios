// Package glint highlights source code one line at a time.
//
// A Lang scans a line from a State and appends the line's tokens to a slice
// the caller owns. The State it returns is the state at the start of the
// next line. A caller that keeps the State of each line start can scan again
// from any line, and stop once the new State at a line start equals the old
// one.
//
// glint uses no regular expressions and no packages outside the standard
// library. In steady state a line costs no allocation.
package glint

import "iter"

// Token is one run of a Class in a line. It packs the run's end, in bytes of
// the line, with its class. A token starts where the one before it ends, and
// the first token starts at 0, so the tokens of a line cover it with no gaps.
type Token uint32

// MaxLine is the longest line glint scans. A longer line is one Text token
// up to MaxLine.
const MaxLine = 1<<24 - 1

func tok(end int, c Class) Token { return Token(uint32(end)<<8 | uint32(c)) }

// End returns the byte offset in the line where t ends.
func (t Token) End() int { return int(t >> 8) }

// Class returns the class of t.
func (t Token) Class() Class { return Class(t) }

// Spans yields each token with the offset where it starts.
func Spans(toks []Token) iter.Seq2[int, Token] {
	return func(yield func(int, Token) bool) {
		start := 0
		for _, t := range toks {
			if !yield(start, t) {
				return
			}
			start = t.End()
		}
	}
}

// State is the scanner state at the start of a line. The zero State is the
// start of a file. States are small, copied by value and comparable with ==.
type State struct {
	v uint64 // mode in bits 0-15, outer 16-31, sub 32-39, aux 40-63
}

// mkState packs a state. aux keeps its low 24 bits.
func mkState(mode, outer uint16, sub Lang, aux uint32) State {
	return State{uint64(mode) | uint64(outer)<<16 | uint64(sub)<<32 | uint64(aux&auxMask)<<40}
}

const auxMask = 1<<24 - 1

// mode is the scanner's own construct open at the end of the line.
func (s State) mode() uint16 { return uint16(s.v) }

// outer is the state of a markup scanner around an embedded language.
func (s State) outer() uint16 { return uint16(s.v >> 16) }

// sub is the embedded language, if any.
func (s State) sub() Lang { return Lang(s.v >> 32) }

// aux is extra data for mode, such as a heredoc delimiter hash.
func (s State) aux() uint32 { return uint32(s.v >> 40) }

func (s State) withModeAux(mode uint16, aux uint32) State {
	return State{s.v&^(0xFFFF|uint64(auxMask)<<40) | uint64(mode) | uint64(aux&auxMask)<<40}
}

func (s State) withSub(l Lang) State {
	return State{s.v&^(0xFF<<32) | uint64(l)<<32}
}

// Lang is a language glint scans. The zero Lang is no language: it gives
// each line one Text token.
type Lang uint8

// Name returns the language's name, such as "go" or "typescript".
func (l Lang) Name() string {
	if int(l) >= len(langs) {
		return ""
	}
	return langs[l].name
}

// Line scans one line, which must not hold a newline, from the state st. It
// appends the line's tokens to toks and returns the state at the start of
// the next line.
func (l Lang) Line(st State, line string, toks []Token) (State, []Token) {
	if len(line) > MaxLine {
		line = line[:MaxLine]
	}
	if l == 0 || int(l) >= len(langs) {
		if line != "" {
			toks = append(toks, tok(len(line), Text))
		}
		return State{}, toks
	}
	if line == "" && st == (State{}) {
		return st, toks
	}
	// The scanner starts on an empty slice, so it never merges into a token
	// of an earlier line. It writes into toks' spare capacity.
	d := &langs[l]
	n := len(toks)
	if n == 0 {
		if d.code != nil {
			return scanCodeSpec(d.code, st, line, toks, 0)
		}
		return d.scan(d, st, line, toks)
	}
	var sub []Token
	if d.code != nil {
		st, sub = scanCodeSpec(d.code, st, line, toks[n:], 0)
	} else {
		st, sub = d.scan(d, st, line, toks[n:])
	}
	if len(sub) > 0 && n < cap(toks) && &toks[:n+1][n] == &sub[0] {
		return st, toks[:n+len(sub)]
	}
	return st, append(toks, sub...)
}

// Langs yields every language glint knows.
func Langs() iter.Seq[Lang] {
	return func(yield func(Lang) bool) {
		for i := 1; i < len(langs); i++ {
			if !yield(Lang(i)) {
				return
			}
		}
	}
}
