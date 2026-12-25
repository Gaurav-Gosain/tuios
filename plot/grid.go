// Package plot draws charts as terminal cells: bar, line, area, sparkline,
// gauge, histogram, heatmap, pie, mirrored bars, inline bars for table
// cells, and a world map.
//
// A chart draws into a Grid of a given width and height. Each cell holds one
// grapheme and a Role, the name of a theme colour such as "series1" or
// "mute". The host maps roles to its own colours at its own colour depth, so
// the package holds no colour and writes no escape sequence.
//
// A Mode picks the glyphs: Braille uses braille dots for lines and areas and
// eighth blocks for bars, Blocks uses only block elements, and ASCII uses
// printable ASCII only. Pick the best mode the terminal and its font can
// show.
//
// A role made by Fade, such as "series1/2", is its base role faded toward
// the ground. Charts grade marks by height with fades.
//
// Every chart is total. NaN and infinite values count as missing, empty data
// draws an empty grid, and a grid is always exactly the size asked for.
package plot

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Mode is the set of glyphs a chart may draw with.
type Mode uint8

// The modes, best first.
const (
	Braille Mode = iota // braille dots and block elements
	Blocks              // block elements only
	ASCII               // printable ASCII only
)

func (m Mode) String() string {
	switch m {
	case Braille:
		return "braille"
	case Blocks:
		return "blocks"
	}
	return "ascii"
}

// Role names a theme colour. The names are the TML roles, plus Track for the
// empty part of a gauge or a bar.
type Role string

// The roles a chart draws with.
const (
	None         Role = ""
	Fg           Role = "fg"
	Dim          Role = "dim"
	Mute         Role = "mute"
	Edge         Role = "edge"
	Track        Role = "track"
	Accent       Role = "accent"
	AccentBright Role = "accent-bright"
	Success      Role = "success"
	Warning      Role = "warning"
	Error        Role = "error"
	Info         Role = "info"
	Series1      Role = "series1"
	Series2      Role = "series2"
	Series3      Role = "series3"
	Series4      Role = "series4"
	Series5      Role = "series5"
	Series6      Role = "series6"
	// Heat1 to Heat5 are a ramp from low to high for a heatmap. They are
	// not TML roles: a host derives them, such as from the ground toward
	// the accent.
	Heat1 Role = "heat1"
	Heat2 Role = "heat2"
	Heat3 Role = "heat3"
	Heat4 Role = "heat4"
	Heat5 Role = "heat5"
)

var heat = [...]Role{Heat1, Heat2, Heat3, Heat4, Heat5}

var series = [...]Role{Series1, Series2, Series3, Series4, Series5, Series6}

// SeriesRole returns the role of series i, counting from 0. It cycles after
// six.
func SeriesRole(i int) Role {
	k := i % len(series)
	if k < 0 {
		k += len(series)
	}
	return series[k]
}

// MaxFade is the deepest step Fade takes a role toward the ground.
const MaxFade = 4

var fadeTable = func() map[Role][MaxFade + 1]Role {
	all := []Role{
		Fg, Dim, Mute, Edge, Track, Accent, AccentBright,
		Success, Warning, Error, Info,
		Series1, Series2, Series3, Series4, Series5, Series6,
		Heat1, Heat2, Heat3, Heat4, Heat5,
	}
	m := make(map[Role][MaxFade + 1]Role, len(all))
	for _, r := range all {
		var row [MaxFade + 1]Role
		row[0] = r
		for k := 1; k <= MaxFade; k++ {
			row[k] = Role(string(r) + "/" + strconv.Itoa(k))
		}
		m[r] = row
	}
	return m
}()

// Fade returns role r faded k steps toward the ground, k from 0 to MaxFade.
// The name is the base role, a slash and the step, such as "series1/2".
// Fade 0 is r itself. A chart grades a mark by height with fades, so the
// tip of a column is brighter than its base.
//
// A host draws fade k as the colour of the base role mixed toward the
// ground by about k fifths, so MaxFade is four fifths of the way. At 16
// colours it may draw a fade in the normal ANSI slot of a bright base
// colour, or the base colour itself.
// Faded splits the name, so a host that knows no fades can drop the step.
func Fade(r Role, k int) Role {
	base, _ := r.Faded()
	k = max(0, min(MaxFade, k))
	if k == 0 || base == None {
		return base
	}
	if row, ok := fadeTable[base]; ok {
		return row[k]
	}
	return Role(string(base) + "/" + strconv.Itoa(k))
}

// Faded returns the base role and the fade step of a role from Fade. A role
// with no step returns itself and 0.
func (r Role) Faded() (base Role, k int) {
	s := string(r)
	if n := len(s); n >= 3 && s[n-2] == '/' && s[n-1] >= '1' && s[n-1] <= '0'+MaxFade {
		return Role(s[:n-2]), int(s[n-1] - '0')
	}
	return r, 0
}

// Cell is one cell of a Grid. Text is one grapheme, or "" for a blank cell.
// Width is the grapheme's width in cells. A wide grapheme takes two cells:
// the second has Width 0 and no Text. Role colours the text. Bg, when set,
// colours the cell's background: a half block uses both to show two
// pixels in one cell.
type Cell struct {
	Text  string
	Width uint8
	Role  Role
	Bg    Role
	Bold  bool
}

// Grid is a chart's output: H rows of W cells.
type Grid struct {
	W, H  int
	Cells []Cell // row-major

	scratch *gridScratch
}

type gridScratch struct {
	sub   *Grid
	px    Pixels
	edges []fadeEdge
}

func (g *Grid) scratchOf() *gridScratch {
	if g.scratch == nil {
		g.scratch = &gridScratch{}
	}
	return g.scratch
}

// MaxSide is the largest width or height of a grid. A larger size is cut
// to it, so a caller cannot make a chart allocate without bound.
const MaxSide = 4096

// NewGrid returns a blank grid. A negative size counts as 0, and a size
// past MaxSide counts as MaxSide.
func NewGrid(w, h int) *Grid {
	w, h = min(max(w, 0), MaxSide), min(max(h, 0), MaxSide)
	g := &Grid{W: w, H: h, Cells: make([]Cell, w*h)}
	for i := range g.Cells {
		g.Cells[i].Width = 1
	}
	return g
}

// Reset resizes g to w by h and blanks every cell. It keeps the cells it
// has when they are enough, so a grid drawn every frame does not allocate.
// A nil g gets a new grid. The size is cut as NewGrid cuts it.
func (g *Grid) Reset(w, h int) *Grid {
	if g == nil {
		return NewGrid(w, h)
	}
	w, h = min(max(w, 0), MaxSide), min(max(h, 0), MaxSide)
	if n := w * h; cap(g.Cells) >= n {
		g.Cells = g.Cells[:n]
	} else {
		g.Cells = make([]Cell, n)
	}
	for i := range g.Cells {
		g.Cells[i] = Cell{Width: 1}
	}
	g.W, g.H = w, h
	return g
}

// At returns the cell at x, y, or a blank cell outside the grid.
func (g *Grid) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= g.W || y >= g.H {
		return Cell{Width: 1}
	}
	return g.Cells[y*g.W+x]
}

func (g *Grid) set(x, y int, text string, role Role) {
	if x < 0 || y < 0 || x >= g.W || y >= g.H {
		return
	}
	g.clearWide(x, y)
	g.Cells[y*g.W+x] = Cell{Text: text, Width: 1, Role: role}
}

func (g *Grid) setBg(x, y int, text string, role, bg Role) {
	if x < 0 || y < 0 || x >= g.W || y >= g.H {
		return
	}
	g.clearWide(x, y)
	g.Cells[y*g.W+x] = Cell{Text: text, Width: 1, Role: role, Bg: bg}
}

func (g *Grid) clearWide(x, y int) {
	c := g.Cells[y*g.W+x]
	if c.Width == 0 && x > 0 {
		g.Cells[y*g.W+x-1] = Cell{Width: 1}
	}
	if c.Width == 2 && x+1 < g.W {
		g.Cells[y*g.W+x+1] = Cell{Width: 1}
	}
}

// Text writes s from x on row y and returns the column after the last cell
// written. It stops at the right edge: a wide grapheme that does not fit is
// left out. Control characters are dropped.
func (g *Grid) Text(x, y int, s string, role Role, bold bool) int {
	if y < 0 || y >= g.H {
		return x
	}
	row := g.Cells[y*g.W : (y+1)*g.W]
	for s != "" {
		if b := s[0]; b >= 0x20 && b < 0x7f && (len(s) == 1 || s[1] < 0x80) {
			if x >= g.W {
				break
			}
			if x >= 0 {
				if row[x].Width != 1 {
					g.clearWide(x, y)
				}
				row[x] = Cell{Text: s[:1], Width: 1, Role: role, Bold: bold}
			}
			x++
			s = s[1:]
			continue
		}
		cl, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(cl):]
		if w <= 0 || isControl(cl) {
			continue
		}
		if !utf8.ValidString(cl) {
			cl, w = "?", 1
		}
		if x+w > g.W {
			break
		}
		if x >= 0 {
			g.clearWide(x, y)
			row[x] = Cell{Text: cl, Width: uint8(w), Role: role, Bold: bold}
			if w == 2 {
				g.clearWide(x+1, y)
				row[x+1] = Cell{Width: 0, Role: role}
			}
		}
		x += w
	}
	return x
}

// TextRight writes s so that it ends at column right, exclusive.
func (g *Grid) TextRight(right, y int, s string, role Role, bold bool) {
	g.Text(right-width(s), y, s, role, bold)
}

// String returns the grid as text, one line per row, with trailing blanks
// cut.
func (g *Grid) String() string {
	var b strings.Builder
	for y := 0; y < g.H; y++ {
		var line strings.Builder
		for x := 0; x < g.W; x++ {
			c := g.Cells[y*g.W+x]
			switch {
			case c.Width == 0:
			case c.Text == "":
				line.WriteByte(' ')
			default:
				line.WriteString(c.Text)
			}
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		if y < g.H-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func width(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if b := s[i]; b >= 0x20 && b < 0x7f {
			j := i + 1
			for j < len(s) && s[j] >= 0x20 && s[j] < 0x7f {
				j++
			}
			if j < len(s) && s[j] >= 0x80 {
				j--
			}
			if j > i {
				n += j - i
				i = j
				continue
			}
		}
		cl, w := ansi.FirstGraphemeCluster(s[i:], ansi.GraphemeWidth)
		i += len(cl)
		if w > 0 && !isControl(cl) {
			n += w
		}
	}
	return n
}

func truncate(s string, n int, tail string) string {
	if width(s) <= n {
		return s
	}
	tw := width(tail)
	if n < tw {
		return ""
	}
	var b strings.Builder
	used := 0
	for s != "" {
		cl, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(cl):]
		if w <= 0 || isControl(cl) {
			continue
		}
		if used+w > n-tw {
			break
		}
		b.WriteString(cl)
		used += w
	}
	return b.String() + tail
}

func isControl(cl string) bool {
	if cl == "" {
		return true
	}
	if cl[0] < 0x80 {
		return cl[0] < 0x20 || cl[0] == 0x7f
	}
	r, _ := utf8.DecodeRuneInString(cl)
	return r < 0x20 || (r >= 0x7f && r < 0xa0)
}
