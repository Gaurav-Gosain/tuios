// Package cellstr measures, cuts and wraps terminal text in cells.
//
// Every function reads ANSI escape sequences as zero-width tokens and keeps
// them, so a cut string keeps its colours and closes its hyperlinks. Width is
// counted per grapheme cluster with the same tables and rules as
// charmbracelet/x/ansi StringWidth (GraphemeWidth method), so the numbers
// match what Lip Gloss and Ultraviolet measure. Printable ASCII takes a fast
// path that checks eight bytes at a time.
package cellstr

import (
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Kind is the kind of one token of a terminal string.
type Kind uint8

const (
	// Text is one grapheme cluster that the terminal prints.
	Text Kind = iota
	// Escape is one escape sequence: CSI, OSC, DCS, APC, PM, SOS or a
	// two-byte ESC sequence. It has no width.
	Escape
	// Control is one C0 control byte or DEL. It has no width.
	Control
)

const (
	lo01 = 0x0101010101010101
	lo20 = 0x2020202020202020
	hi80 = 0x8080808080808080
)

func load64(s string, i int) uint64 {
	_ = s[i+7]
	return uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
		uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
}

// asciiEnd returns the end of the run of printable ASCII bytes that starts
// at i. Each byte of the run is one cell. When the run is followed by a
// non-ASCII byte, the last ASCII byte is left out, because a combining mark
// can join it into one cluster.
func asciiEnd(s string, i int) int {
	j := i
	for j+8 <= len(s) {
		x := load64(s, j)
		// A byte below 0x20 borrows, a byte of 0x7f or more sets the high
		// bit after the add, and any byte of 0x80 or more has it set. A
		// borrow or carry only spreads from a byte that already fails.
		if ((x-lo20)|(x+lo01)|x)&hi80 != 0 {
			break
		}
		j += 8
	}
	for j < len(s) && s[j] >= 0x20 && s[j] < 0x7f {
		j++
	}
	if j > i && j < len(s) && s[j] >= 0x80 {
		j--
	}
	return j
}

// PrintableASCII returns the length of the leading run of s that is printable
// ASCII and that a following combining mark cannot change. Each byte of that
// prefix is one cell.
func PrintableASCII(s string) int { return asciiEnd(s, 0) }

// escLen returns the length of the escape sequence that starts at s[i], which
// is ESC. It follows the VT500 parser that charmbracelet/x/ansi uses, so
// malformed sequences measure the same: a C0 control inside a sequence runs
// without ending it, CAN and SUB end it, another ESC starts a new one, and a
// UTF-8 lead byte ends a sequence that cannot hold text. An unterminated
// sequence runs to the end of s.
func escLen(s string, i int) int {
	n := escScan(s, i)
	if n < 0 {
		return -n
	}
	return n
}

// escScan is escLen with a sign: the length is negative when the sequence
// has no terminator of its own and ends where the next byte or the string
// ends. Such a sequence reads differently when other bytes follow it.
func escScan(s string, i int) int {
	j := i + 1
	// Escape and escape-intermediate states.
	inter := false
	for j < len(s) {
		c := s[j]
		switch {
		case c == 0x1b:
			return -(j - i)
		case c == 0x18 || c == 0x1a:
			return j + 1 - i
		case c < 0x20 || c == 0x7f:
			j++
			continue
		case c <= 0x2f:
			inter = true
			j++
			continue
		case reenter(c):
			return -(j - i)
		case c >= 0x80:
			return j + 1 - i
		case inter:
			return j + 1 - i
		case c == '[':
			return csiLen(s, i, j+1)
		case c == ']':
			return oscLen(s, i, j+1)
		case c == 'P':
			return dcsLen(s, i, j+1)
		case c == 'X' || c == '^' || c == '_':
			return sosLen(s, i, j+1)
		}
		return j + 1 - i
	}
	return -(len(s) - i)
}

func csiLen(s string, i, j int) int {
	inter := false
	for j < len(s) {
		c := s[j]
		switch {
		case c == 0x1b:
			return -(j - i)
		case c == 0x18 || c == 0x1a:
			return j + 1 - i
		case c < 0x20 || c == 0x7f:
		case c <= 0x2f:
			inter = true
		case c <= 0x3f:
			if inter {
				return j + 1 - i
			}
		case c <= 0x7e:
			return j + 1 - i
		case reenter(c):
			return -(j - i)
		default:
			return j + 1 - i
		}
		j++
	}
	return -(len(s) - i)
}

func oscLen(s string, i, j int) int {
	for j < len(s) {
		switch s[j] {
		case 0x07, 0x18, 0x1a, 0x9c:
			return j + 1 - i
		case 0x1b:
			if j+1 < len(s) && s[j+1] == '\\' {
				return j + 2 - i
			}
			return -(j - i)
		}
		j++
	}
	return -(len(s) - i)
}

func dcsLen(s string, i, j int) int {
	// Entry, parameter and intermediate states, as in x/ansi. A final byte
	// starts the data string, and so does a parameter byte after an
	// intermediate. In the entry state, ESC and BS to CR start it too.
	const entry, param, inter = 0, 1, 2
	state := entry
	for j < len(s) {
		c := s[j]
		switch {
		case c == 0x18 || c == 0x1a:
			return j + 1 - i
		case state == entry && (c == 0x1b || c >= 0x08 && c <= 0x0d):
			j++
			return dcsString(s, i, j)
		case c == 0x1b, reenter(c):
			return -(j - i)
		case c >= 0x80:
			return j + 1 - i
		case c >= 0x40 && c <= 0x7e:
			return dcsString(s, i, j+1)
		case c >= 0x30 && c <= 0x3f:
			if state == inter {
				return dcsString(s, i, j+1)
			}
			state = param
		case c >= 0x20 && c <= 0x2f:
			state = inter
		}
		j++
	}
	return -(len(s) - i)
}

// dcsString runs to ST, CAN or SUB and takes any other byte.
func dcsString(s string, i, j int) int {
	for j < len(s) {
		switch s[j] {
		case 0x18, 0x1a, 0x9c:
			return j + 1 - i
		case 0x1b:
			if j+1 < len(s) && s[j+1] == '\\' {
				return j + 2 - i
			}
			return -(j - i)
		}
		j++
	}
	return -(len(s) - i)
}

func sosLen(s string, i, j int) int {
	for j < len(s) {
		c := s[j]
		switch {
		case c == 0x18 || c == 0x1a:
			return j + 1 - i
		case c == 0x1b:
			if j+1 < len(s) && s[j+1] == '\\' {
				return j + 2 - i
			}
			return -(j - i)
		case reenter(c):
			return -(j - i)
		case c >= 0x80:
			return j + 1 - i
		}
		j++
	}
	return -(len(s) - i)
}

// reenter reports whether byte c, met inside a sequence, ends it and starts
// over in the ground state: a C1 control or a UTF-8 lead byte. x/ansi acts on
// these in every state except the OSC and DCS data strings.
func reenter(c byte) bool {
	return c >= 0x80 && c <= 0x9f || c >= 0xc2 && c <= 0xf4
}

// c1Len returns the length of the zero-width token at s[0], a byte of 0x80
// or more that cannot start UTF-8: a C1 control, which can open a CSI, DCS,
// OSC or SOS/PM/APC sequence, or a stray byte that x/ansi ignores.
func c1Len(s string) int {
	n := 1
	switch s[0] {
	case 0x9b:
		n = csiLen(s, 0, 1)
	case 0x90:
		n = dcsLen(s, 0, 1)
	case 0x9d:
		n = oscLen(s, 0, 1)
	case 0x98, 0x9e, 0x9f:
		n = sosLen(s, 0, 1)
	}
	return max(n, -n)
}

// cluster returns the size and width of the grapheme cluster at the start of
// s, which is not empty and does not start with a control byte.
func cluster(s string) (int, int) {
	if len(s) == 1 || s[1] < 0x80 {
		if s[0] < 0x80 {
			return 1, asciiWidth(s[0])
		}
	}
	if c := s[0]; c >= 0x80 && (c < 0xc2 || c > 0xf4) {
		return c1Len(s), 0
	}
	g := graphemes.FromString(s).First()
	return len(g), ClusterWidth(g)
}

// Next returns the first token of s: its size in bytes, its width in cells
// and its kind. Next of an empty string is (0, 0, Text).
func Next(s string) (size, width int, kind Kind) {
	if s == "" {
		return 0, 0, Text
	}
	switch c := s[0]; {
	case c == 0x1b:
		return escLen(s, 0), 0, Escape
	case c < 0x20 || c == 0x7f:
		return 1, 0, Control
	}
	if c := s[0]; c >= 0x80 && (c < 0xc2 || c > 0xf4) {
		return c1Len(s), 0, Control
	}
	n, w := cluster(s)
	return n, w, Text
}

// Width returns the width of s in cells. Escape sequences and control bytes
// count as zero. It does not split lines: a newline is a control byte.
func Width(s string) int {
	w := 0
	for i := 0; i < len(s); {
		if j := asciiEnd(s, i); j > i {
			w += j - i
			i = j
			continue
		}
		switch c := s[i]; {
		case c == 0x1b:
			i += csiFast(s, i)
		case c < 0x20 || c == 0x7f:
			i++
		default:
			n, cw := cluster(s[i:])
			w += cw
			i += n
		}
	}
	return w
}

// csiFast returns the length of the escape sequence at s[i]. It reads the
// common plain CSI form (parameters, then a final byte) inline and leaves
// everything else to escLen.
func csiFast(s string, i int) int {
	if i+2 < len(s) && s[i+1] == '[' {
		j := i + 2
		for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
			j++
		}
		if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1 - i
		}
	}
	return escLen(s, i)
}

// ClusterWidth returns the width of one grapheme cluster g in cells: 0, 1
// or 2.
func ClusterWidth(g string) int {
	if len(g) == 0 {
		return 0
	}
	if len(g) == 1 {
		return asciiWidth(g[0])
	}
	if g[0] <= 0x1f {
		return 0
	}
	p, sz := lookup(g)
	prop := property(p)
	if prop != _Wide && sz > 0 && len(g) >= sz+3 && g[sz] == 0xef && g[sz+1] == 0xb8 && g[sz+2] == 0x8f {
		prop = _Wide // VS16 asks for emoji presentation.
	}
	switch prop {
	case _Zero_Width:
		return 0
	case _Wide:
		return 2
	}
	return 1
}

func asciiWidth(b byte) int {
	if b <= 0x1f || b == 0x7f {
		return 0
	}
	return 1
}
