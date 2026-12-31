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
	"unicode/utf8"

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

func asciiEnd(s string, i int) int {
	j := asciiRun(s, i)
	if j > i && j < len(s) && s[j] >= 0x80 {
		j--
	}
	return j
}

func asciiRun(s string, i int) int {
	j := i
	for j+8 <= len(s) {
		x := load64(s, j)
		if ((x-lo20)|(x+lo01)|x)&hi80 != 0 {
			break
		}
		j += 8
	}
	for j < len(s) && s[j] >= 0x20 && s[j] < 0x7f {
		j++
	}
	return j
}

// PrintableASCII returns the length of the leading run of s that is printable
// ASCII and that a following combining mark cannot change. Each byte of that
// prefix is one cell.
func PrintableASCII(s string) int { return asciiEnd(s, 0) }

func escLen(s string, i int) int {
	n := escScan(s, i)
	if n < 0 {
		return -n
	}
	return n
}

func escScan(s string, i int) int {
	j := i + 1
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
			return stringSpan(s[i:], controlStringLen(s, i, j+1, true))
		case c == 'P':
			return stringSpan(s[i:], dcsLen(s, i, j+1))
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

// ansi.StringWidth ends OSC and DCS at the byte 0x9c, even inside UTF-8.
// Interpret the rest of that rune as controls, but keep it in the same
// zero-width span so a cut cannot split the rune. A control can itself
// start another string. Follow those transitions without recursion.
func stringSpan(s string, n int) int {
	for n > 0 && n < len(s) && s[n-1] == 0x9c && !utf8.RuneStart(s[n]) {
		start := n - 1
		for start > 0 && n-start < utf8.UTFMax && !utf8.RuneStart(s[start]) {
			start--
		}
		_, size := utf8.DecodeRuneInString(s[start:])
		end := start + size
		if n >= end {
			break
		}
		for n < end {
			step := c1Sequence(s[n:])
			if step < 0 && n-step >= end {
				return step - n
			}
			n += max(step, -step)
		}
	}
	return n
}

// OSC and DCS accept high bytes as data except ST. Only OSC ends at BEL.
// Skip the common payload range with a single comparison.
func controlStringLen(s string, i, j int, bel bool) int {
	for ; j < len(s); j++ {
		c := s[j]
		if c >= 0x20 && c < 0x9c {
			continue
		}
		if c == 0x1b {
			if j+1 < len(s) && s[j+1] == '\\' {
				return j + 2 - i
			}
			return -(j - i)
		}
		if c == 0x9c || c == 0x18 || c == 0x1a || bel && c == 0x07 {
			return j + 1 - i
		}
	}
	return -(len(s) - i)
}

func dcsLen(s string, i, j int) int {
	const entry, param, inter = 0, 1, 2
	state := entry
	for j < len(s) {
		c := s[j]
		switch {
		case c == 0x18 || c == 0x1a:
			return j + 1 - i
		case state == entry && (c == 0x1b || c >= 0x08 && c <= 0x0d):
			j++
			return controlStringLen(s, i, j, false)
		case c == 0x1b, reenter(c):
			return -(j - i)
		case c >= 0x80:
			return j + 1 - i
		case c >= 0x40 && c <= 0x7e:
			return controlStringLen(s, i, j+1, false)
		case c >= 0x30 && c <= 0x3f:
			if state == inter {
				return controlStringLen(s, i, j+1, false)
			}
			state = param
		case c >= 0x20 && c <= 0x2f:
			state = inter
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

func reenter(c byte) bool {
	return c >= 0x80 && c <= 0x9f || c >= 0xc2 && c <= 0xf4
}

func c1Len(s string) int {
	n := c1Scan(s)
	return max(n, -n)
}

func c1Scan(s string) int {
	return stringSpan(s, c1Sequence(s))
}

func c1Sequence(s string) int {
	switch s[0] {
	case 0x9b:
		return csiLen(s, 0, 1)
	case 0x90:
		return dcsLen(s, 0, 1)
	case 0x9d:
		return controlStringLen(s, 0, 1, true)
	case 0x98, 0x9e, 0x9f:
		return sosLen(s, 0, 1)
	}
	return 1
}

func fastStandalone3(s string) (int, bool) {
	if len(s) < 3 {
		return 0, false
	}
	b0, b1, b2 := s[0], s[1], s[2]
	if b0 < 0xe2 || b0 > 0xe9 || b1&0xc0 != 0x80 || b2&0xc0 != 0x80 {
		return 0, false
	}
	r := rune(b0&0x0f)<<12 | rune(b1&0x3f)<<6 | rune(b2&0x3f)
	switch {
	case r >= 0x4E00 && r <= 0x9FFF:
		return 2, true
	case r >= 0x2500 && r <= 0x259F:
		return 1, true
	case r >= 0x3041 && r <= 0x3096, r >= 0x30A1 && r <= 0x30FA:
		return 2, true
	}
	return 0, false
}

func cluster(s string) (int, int) {
	if len(s) == 1 || s[1] < 0x80 {
		if s[0] < 0x80 {
			return 1, asciiWidth(s[0])
		}
	}
	if c := s[0]; c >= 0x80 && (c < 0xc2 || c > 0xf4) {
		return c1Len(s), 0
	}
	if w, ok := fastStandalone3(s); ok {
		if len(s) == 3 || s[3] < 0x80 {
			return 3, w
		}
		if _, nextOK := fastStandalone3(s[3:]); nextOK {
			return 3, w
		}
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
		c := s[i]
		if c >= 0x20 && c < 0x7f {
			j := i + 1
			if x := uint64(0); i+8 <= len(s) {
				x = load64(s, i)
				if ((x-lo20)|(x+lo01)|x)&hi80 == 0 {
					j = asciiRun(s, i+8)
				}
			}
			for j < len(s) && s[j] >= 0x20 && s[j] < 0x7f {
				j++
			}
			if j < len(s) && s[j] >= 0x80 {
				j--
			}
			if j > i {
				w += j - i
				i = j
				continue
			}
		}
		switch {
		case c == 0x1b:
			if i+2 < len(s) && s[i+1] == '[' {
				j := i + 2
				for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
					j++
				}
				if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
					i = j + 1
					continue
				}
			}
			i += escLen(s, i)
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

func csiFastScan(s string, i int) int {
	if i+2 < len(s) && s[i+1] == '[' {
		j := i + 2
		for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
			j++
		}
		if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1 - i
		}
	}
	return escScan(s, i)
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
		prop = _Wide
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
