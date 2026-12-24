package plot

// Digits is a number in big pixel digits: each figure is 3 pixels wide and
// 5 tall, on half blocks, so the number is 3 rows tall. It draws figures,
// space, and the marks . , : - + / $ and %. Other characters draw as a space.
// Drawable reports whether the text has such a character.
// In ASCII mode the number is plain bold text on the middle row.
type Digits struct {
	Text string
	Role Role // Fg when empty
}

const digitRows = 3

var digitFont = [...]struct {
	r    byte
	w    uint8
	bits [6]uint8
}{
	{'0', 3, [6]uint8{7, 5, 5, 5, 7}},
	{'1', 3, [6]uint8{2, 6, 2, 2, 7}},
	{'2', 3, [6]uint8{7, 1, 7, 4, 7}},
	{'3', 3, [6]uint8{7, 1, 7, 1, 7}},
	{'4', 3, [6]uint8{5, 5, 7, 1, 1}},
	{'5', 3, [6]uint8{7, 4, 7, 1, 7}},
	{'6', 3, [6]uint8{7, 4, 7, 5, 7}},
	{'7', 3, [6]uint8{7, 1, 1, 1, 1}},
	{'8', 3, [6]uint8{7, 5, 7, 5, 7}},
	{'9', 3, [6]uint8{7, 5, 7, 1, 7}},
	{'.', 1, [6]uint8{0, 0, 0, 0, 1}},
	{',', 1, [6]uint8{0, 0, 0, 0, 1, 1}},
	{':', 1, [6]uint8{0, 1, 0, 1, 0}},
	{'-', 3, [6]uint8{0, 0, 7, 0, 0}},
	{'+', 3, [6]uint8{0, 2, 7, 2, 0}},
	{'%', 3, [6]uint8{5, 1, 2, 4, 5}},
	{'$', 3, [6]uint8{3, 6, 3, 3, 6}},
	{'/', 3, [6]uint8{1, 1, 2, 4, 4}},
	{' ', 2, [6]uint8{}},
}

func glyphOf(r rune) int {
	for i, g := range digitFont {
		if rune(g.r) == r {
			return i
		}
	}
	return len(digitFont) - 1
}

// Drawable reports whether every character of the text has a big form, so a
// host can write other text, such as a word, in its normal size.
func (d Digits) Drawable() bool {
	for _, r := range d.Text {
		if r != ' ' && glyphOf(r) == len(digitFont)-1 {
			return false
		}
	}
	return d.Text != ""
}

// Width is the number of cells the number takes in mode m.
func (d Digits) Width(m Mode) int {
	if m == ASCII {
		return width(d.Text)
	}
	n := 0
	for _, r := range d.Text {
		n += int(digitFont[glyphOf(r)].w) + 1
	}
	return max(n-1, 0)
}

// Rows is the number of rows the number takes: 3.
func (d Digits) Rows() int { return digitRows }

// DrawTo draws the number into g, which it resizes to Width by Rows and
// clears. A nil g makes a new one.
func (d Digits) DrawTo(g *Grid, m Mode) *Grid {
	role := d.Role
	if role == None {
		role = Fg
	}
	g = g.Reset(d.Width(m), digitRows)
	if m == ASCII {
		g.Text(0, 1, d.Text, role, true)
		return g
	}
	x := 0
	for _, r := range d.Text {
		gl := digitFont[glyphOf(r)]
		for cy := range digitRows {
			for cx := range int(gl.w) {
				bit := uint8(1) << (int(gl.w) - 1 - cx)
				top, bot := gl.bits[cy*2]&bit != 0, gl.bits[cy*2+1]&bit != 0
				switch {
				case top && bot:
					g.set(x+cx, cy, "█", role)
				case top:
					g.set(x+cx, cy, "▀", role)
				case bot:
					g.set(x+cx, cy, "▄", role)
				}
			}
		}
		x += int(gl.w) + 1
	}
	return g
}
