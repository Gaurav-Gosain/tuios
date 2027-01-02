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

func terminatorEnd(s string, j int) int {
	start := j
	for start > 0 && j-start < utf8.UTFMax-1 && !utf8.RuneStart(s[start]) {
		start--
	}
	_, n := utf8.DecodeRuneInString(s[start:])
	return max(j+1, start+n)
}

func oscLen(s string, i, j int) int {
	for j < len(s) {
		switch s[j] {
		case 0x9c:
			return terminatorEnd(s, j) - i
		case 0x07, 0x18, 0x1a:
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

func dcsString(s string, i, j int) int {
	for j < len(s) {
		switch s[j] {
		case 0x9c:
			return terminatorEnd(s, j) - i
		case 0x18, 0x1a:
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

func reenter(c byte) bool {
	return c >= 0x80 && c <= 0x9f || c >= 0xc2 && c <= 0xf4
}

func c1Len(s string) int {
	n := c1Scan(s)
	return max(n, -n)
}

func c1Scan(s string) int {
	switch s[0] {
	case 0x9b:
		return csiLen(s, 0, 1)
	case 0x90:
		return dcsLen(s, 0, 1)
	case 0x9d:
		return oscLen(s, 0, 1)
	case 0x98, 0x9e, 0x9f:
		return sosLen(s, 0, 1)
	}
	return 1
}

const standaloneTableLen = 0x3100

var standaloneTable [standaloneTableLen]uint8

var standaloneRanges = [...]struct {
	lo, hi uint16
	width  uint8
}{
	{0x00A0, 0x00A8, 1}, {0x00AA, 0x00AC, 1}, {0x00AF, 0x02FF, 1},
	{0x0370, 0x0377, 1}, {0x037A, 0x037F, 1}, {0x0384, 0x038A, 1}, {0x038C, 0x038C, 1},
	{0x038E, 0x03A1, 1}, {0x03A3, 0x0482, 1}, {0x048A, 0x052F, 1},
	{0x0531, 0x0556, 1}, {0x0559, 0x058A, 1}, {0x05D0, 0x05EA, 1},
	{0x0606, 0x060F, 1}, {0x061D, 0x064A, 1}, {0x0660, 0x066F, 1}, {0x0671, 0x06D5, 1}, {0x06EE, 0x070D, 1},
	{0x10D0, 0x10FF, 1}, {0x1E00, 0x1F15, 1},
	{0x2010, 0x2027, 1}, {0x202F, 0x203B, 1}, {0x20A0, 0x20C0, 1},
	{0x2190, 0x2193, 1}, {0x219A, 0x21A8, 1}, {0x21AB, 0x2319, 1},
	{0x2500, 0x25A9, 1}, {0x25AC, 0x25B5, 1}, {0x25B7, 0x25BF, 1}, {0x25C1, 0x25FA, 1},
	{0x2717, 0x271C, 1}, {0x2765, 0x2794, 1}, {0x2800, 0x28FF, 1},
	{0x3000, 0x3029, 2}, {0x3041, 0x3096, 2}, {0x309B, 0x30FF, 2},
}

func init() {
	for _, s := range standaloneRanges {
		for r := s.lo; r <= s.hi; r++ {
			standaloneTable[r] = s.width
		}
	}
}

func standalone(s string) (size, width int) {
	if len(s) < 2 || s[1]&0xc0 != 0x80 {
		return 0, 0
	}
	b0 := s[0]
	if b0 >= 0xc2 && b0 < 0xe0 {
		if w := standaloneTable[rune(b0&0x1f)<<6|rune(s[1]&0x3f)]; w > 0 {
			return 2, int(w)
		}
		return 0, 0
	}
	if b0 < 0xe0 || b0 > 0xef || len(s) < 3 || s[2]&0xc0 != 0x80 {
		return 0, 0
	}
	r := rune(b0&0x0f)<<12 | rune(s[1]&0x3f)<<6 | rune(s[2]&0x3f)
	switch {
	case r < 0x800:
		return 0, 0
	case r < standaloneTableLen:
		if w := standaloneTable[r]; w > 0 {
			return 3, int(w)
		}
	case r >= 0x3400 && r <= 0x9FFF, r >= 0xAC00 && r <= 0xD7A3, r >= 0xFF01 && r <= 0xFF60:
		return 3, 2
	case r >= 0xE000 && r <= 0xF8FF, r >= 0xFF61 && r <= 0xFF9D:
		return 3, 1
	}
	return 0, 0
}

func standaloneRun(s string) (size, width int) {
	n, w := standalone(s)
	for n > 0 {
		end := size + n
		if end == len(s) || s[end] < 0x80 {
			return end, width + w
		}
		next, nextW := standalone(s[end:])
		if next == 0 {
			break
		}
		size, width = end, width+w
		n, w = next, nextW
	}
	return size, width
}

func cluster(s string) (int, int) {
	if s[0] < 0x80 && (len(s) == 1 || s[1] < 0x80) {
		return 1, asciiWidth(s[0])
	}
	if c := s[0]; c >= 0x80 && (c < 0xc2 || c > 0xf4) {
		return c1Len(s), 0
	}
	if c := s[0]; c != 0xe0 && c < 0xf0 {
		n, w := 1, 1
		if c < 0x20 || c >= 0x7f {
			n, w = standalone(s)
		}
		if n > 0 {
			if n == len(s) || s[n] < 0x80 {
				return n, w
			}
			if next, _ := standalone(s[n:]); next > 0 {
				return n, w
			}
		}
	}
	return segment(s)
}

func segment(s string) (int, int) {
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
			n, cw := 0, 0
			if c != 0xe0 && c < 0xf0 {
				n, cw = standaloneRun(s[i:])
			}
			if n == 0 {
				n, cw = cluster(s[i:])
			}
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
