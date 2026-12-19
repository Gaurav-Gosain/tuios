package tuie2e

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

type overlayLayoutRun struct {
	name       string
	cols, rows int
	theme      string
	env        []string
}

func overlayLayoutRuns() []overlayLayoutRun {
	var runs []overlayLayoutRun
	for _, size := range [][2]int{{120, 40}, {80, 24}} {
		for _, look := range chromeLooks {
			runs = append(runs, overlayLayoutRun{
				name: look.name + "-" + itoa(size[0]) + "x" + itoa(size[1]) + "-truecolor",
				cols: size[0], rows: size[1], theme: look.theme,
				env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"},
			})
		}
	}
	for _, d := range chromeDepths[:2] {
		for _, look := range chromeLooks {
			runs = append(runs, overlayLayoutRun{
				name: look.name + "-120x40-" + d.name,
				cols: 120, rows: 40, theme: look.theme, env: d.env,
			})
		}
	}
	return runs
}

func span(line string, from, to int) string {
	r := []rune(line)
	for len(r) < to {
		r = append(r, ' ')
	}
	return string(r[from:to])
}

func runeCol(line, needle string) int {
	before, _, ok := strings.Cut(line, needle)
	if !ok {
		return -1
	}
	return len([]rune(before))
}

// TestOverlayLayouts opens the palette, the which-key menu and an empty list
// in each run and holds each to its layout.
//
//   - Palette, nothing typed: the first list row is the "Run" header, set at
//     the body's left edge; every command name starts two cells in, on one
//     column; no row carries a bracketed category tag.
//   - Palette, "win" typed: no header rows and no tags; the category is in a
//     column on the right.
//   - Palette, no match: "No matching commands" is centred in the body with
//     "esc close" under it.
//   - Which-key: sections with headings, at least two headings on one row, the
//     submenus marked with the chevron after the label, no "..." anywhere, and no "+N more" at
//     either size. At 120x40 the menu takes at most 18 rows, where it took 36
//     as one column.
//   - Which-key at 16 colours: a hairline frame round it. Its surface is the
//     ground there, and without the frame the panel had no edge and cut the
//     window border under it off mid-line.
//
// How this could pass wrongly, written down first:
//   - The palette could be found on a stale frame. Each step waits for text
//     only that state draws: "Run a program" under the "Run" header, a
//     category word right of "win" matches, the empty message.
//   - A header could be mistaken for a command and a command for a header.
//     Headers are found by their exact category text at the body's edge, and
//     names by their known text.
//   - The which-key height could be measured on a partial frame. It is read
//     once "Workspace" and "Help" are both on screen, a middle column and the
//     last one. The headings are not waited for, so a menu drawn without them
//     fails the heading check rather than the wait.
//
// Negative controls (NEGATIVE_CONTROLS.md): with paletteGrouped always false,
// the header check fails; with the prefix menu handed over as one untitled
// group, the shared-row check fails; with the list overlay's empty state back
// to a line at the top left, the centring check fails; without FrameBlock,
// the 16 colour frame check fails.
func TestOverlayLayouts(t *testing.T) {
	for _, run := range overlayLayoutRuns() {
		t.Run(run.name, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			useShippedLooks(base)
			if run.theme != "" {
				writeConfig(t, base, "[appearance]\ntheme = \""+run.theme+"\"\n")
			}
			if out, err := tuiosCLI(t, base, "new", "e2e-layout", "--detach"); err != nil {
				t.Fatalf("create session: %v\n%s", err, out)
			}
			term := startIn(t, base, startOpts{cols: run.cols, rows: run.rows,
				args: []string{"attach", "e2e-layout"}, shippedLooks: true, env: run.env})
			if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
				t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
			}
			windowManagementMode(t, term)
			dir := artifactDir(t)
			host := hostPalette(t, run.theme)
			shot := func(name string) {
				t.Helper()
				if err := settleScreen(term, uiTimeout); err != nil {
					t.Fatalf("%s: the screen never settled: %v", name, err)
				}
				saveArtifact(t, term, dir, name)
				savePNG(t, term.Screen(), host, dir, name)
			}

			sendKeys(t, term, legacyCtrlP)
			waitScreen(t, term, "the palette never opened", paletteTitle, "Run a program")
			shot("palette-grouped")
			checkPaletteGrouped(t, term)

			sendKeys(t, term, "w", "i", "n")
			waitPaletteQuery(t, term, "win")
			waitScreen(t, term, "the palette never filtered", "Navigation")
			shot("palette-filtered")
			checkPaletteFiltered(t, term)

			sendKeys(t, term, "q", "q", "q")
			waitScreen(t, term, "the palette never emptied", "No matching commands")
			shot("palette-empty")
			checkCentredEmpty(t, term, "No matching commands", paletteEmptyHint(term))
			closePalette(t, term, "after the empty state")

			sendKeys(t, term, tuitest.Ctrl('b'))
			waitScreen(t, term, "which-key never drew", "prefix", "Workspace", "Help")
			shot("which-key")
			checkWhichKey(t, term, run.cols >= 120)
			if strings.HasSuffix(run.name, "-16") {
				checkWhichKeyFramed(t, term)
				checkSlotInk(t, term)
			}
			sendKeys(t, term, tuitest.Esc)
			waitGone(t, term, "which-key", "Equalize splits")

			sendKeys(t, term, tuitest.Ctrl('b'), "S")
			waitScreen(t, term, "go-to never opened on the sessions", "Go to", "e2e-layout")
			sendKeys(t, term, "q", "q", "q", "q")
			waitScreen(t, term, "go-to never emptied", "enter makes it")
			shot("switcher-empty")
			checkCentredEmpty(t, term, "No session 'qqqq': enter makes it", "esc close")
			sendKeys(t, term, tuitest.Esc)
			waitGone(t, term, "go-to", "enter makes it")
			t.Logf("frames in %s", dir)
		})
	}
}

func paletteBody(t *testing.T, term *tuitest.Terminal) (s tuitest.Screen, left, right, first, last int) {
	t.Helper()
	s = term.Screen()
	title := rowWith(s, paletteTitle)
	if title < 0 {
		t.Fatalf("no palette on screen\n%s", term.Snapshot())
	}
	edge := title + 3
	col, w := longestEdgeRun(s.Line(edge))
	if w < 20 {
		edge, col, w = fieldRingBottom(s, title)
	}
	if w < 20 {
		t.Fatalf("no search rule or field edge under the palette's title\n%s", term.Snapshot())
	}
	_, rows := s.Size()
	if r := []rune(s.Line(edge)); col < len(r) && r[col] == '▀' {
		col++
		first, last := -1, -1
		for y := edge + 1; y < rows; y++ {
			row := span(s.Line(y), col, col+w)
			if strings.Contains(row, " close") {
				break
			}
			if strings.TrimSpace(row) == "" {
				continue
			}
			if first < 0 {
				first = y
			}
			last = y
		}
		if first < 0 {
			t.Fatalf("no rows in the palette's list\n%s", term.Snapshot())
		}
		return s, col, col + w, first, last
	}
	count := -1
	for y := edge + 1; y < rows; y++ {
		if strings.Contains(s.Line(y), " commands") || strings.TrimSpace(span(s.Line(y), col, col+w)) == "" {
			count = y
			break
		}
	}
	if count < 0 {
		t.Fatalf("no end to the palette's list\n%s", term.Snapshot())
	}
	return s, col, col + w, edge + 1, count - 1
}

func fieldRingBottom(s tuitest.Screen, title int) (y, col, width int) {
	for y = title + 1; y <= title+5; y++ {
		runes := []rune(s.Line(y))
		for i, r := range runes {
			if r != '╰' {
				continue
			}
			j := i + 1
			for j < len(runes) && runes[j] == '─' {
				j++
			}
			if j < len(runes) && runes[j] == '╯' && j-i-1 >= 20 {
				return y, i, j - i + 1
			}
		}
	}
	return -1, 0, 0
}

func checkPaletteGrouped(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	s, left, right, first, last := paletteBody(t, term)
	cell := func(y int) string { return span(s.Line(y), left, right) }
	if got := strings.TrimSpace(cell(first)); got != "Run" {
		t.Fatalf("the palette's first row is %q, want the Run header\n%s", got, term.Snapshot())
	}
	headers := 0
	for y := first; y <= last; y++ {
		row := cell(y)
		if strings.TrimSpace(row) == "" {
			continue
		}
		if strings.Contains(row, "[") {
			t.Errorf("row %d carries a bracketed tag: %q\n%s", y, row, term.Snapshot())
		}
		if !strings.HasPrefix(row, " ") {
			headers++
			continue
		}
		r := []rune(row)
		if len(r) < 3 || r[2] == ' ' {
			t.Errorf("row %d does not start its name on the name column: %q\n%s", y, row, term.Snapshot())
		}
	}
	if headers < 2 {
		t.Errorf("the grouped palette shows %d headers, want at least two\n%s", headers, term.Snapshot())
	}
}

func checkPaletteFiltered(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	s, left, right, first, last := paletteBody(t, term)
	categories := 0
	for y := first; y <= last; y++ {
		row := span(s.Line(y), left, right)
		if strings.TrimSpace(row) == "" {
			continue
		}
		if strings.Contains(row, "[") {
			t.Errorf("row %d carries a bracketed tag: %q\n%s", y, row, term.Snapshot())
		}
		r := []rune(row)
		if len(r) < 3 || r[2] == ' ' || !strings.HasPrefix(row, "  ") && !strings.HasPrefix(row, "› ") {
			t.Errorf("row %d is not a command on the name column: %q\n%s", y, row, term.Snapshot())
		}
		for _, c := range []string{"Window", "Navigation", "Layout", "Session"} {
			if strings.HasSuffix(strings.TrimRight(row, " "), c) {
				categories++
				break
			}
		}
	}
	if categories == 0 {
		t.Errorf("no filtered row names its category on the right\n%s", term.Snapshot())
	}
}

func waitPaletteQuery(t *testing.T, term *tuitest.Terminal, q string) {
	t.Helper()
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		y := rowWith(s, paletteTitle)
		return y >= 0 && strings.Contains(s.Line(y+2), q)
	}, uiTimeout); err != nil {
		t.Fatalf("the palette's search line never showed %q: %v\n%s", q, err, term.Snapshot())
	}
}

func paletteEmptyHint(term *tuitest.Terminal) string {
	s := term.Screen()
	if y := rowWith(s, paletteTitle); y >= 0 && isFieldEdge(s.Line(y+3)) && strings.Contains(s.Line(y+3), "▀") {
		return ""
	}
	return "esc close"
}

func fieldBoxRun(line string) (col, width int) {
	runes := []rune(line)
	for i, r := range runes {
		if r != '╰' {
			continue
		}
		j := i + 1
		for j < len(runes) && runes[j] == '─' {
			j++
		}
		if j < len(runes) && runes[j] == '╯' && j-i-1 > width {
			col, width = i+1, j-i-1
		}
	}
	return col, width
}

func checkCentredEmpty(t *testing.T, term *tuitest.Terminal, message, hint string) {
	t.Helper()
	s := term.Screen()
	y := rowWith(s, message)
	if y < 0 {
		t.Fatalf("no %q on screen\n%s", message, term.Snapshot())
	}
	_, rows := s.Size()
	left, width := -1, 0
	for r := y - 1; r >= max(y-6, 0) && width < 20; r-- {
		left, width = longestEdgeRun(s.Line(r))
	}
	for r := y; r < rows && width < 20; r++ {
		left, width = longestRuleRun(s.Line(r))
	}
	for r := y - 1; r >= max(y-10, 0) && width < 20; r-- {
		left, width = fieldBoxRun(s.Line(r))
	}
	if width < 20 {
		t.Fatalf("no rule or field edge near %q\n%s", message, term.Snapshot())
	}
	line := s.Line(y)
	text := strings.TrimSpace(span(line, left, left+width))
	start := runeCol(line, text)
	mid := start + len([]rune(text))/2
	if d := mid - (left + width/2); d < -1 || d > 1 {
		t.Errorf("%q is centred on column %d, the body's middle is %d\n%s", text, mid, left+width/2, term.Snapshot())
	}
	if hint == "" {
		return
	}
	hy := -1
	for r := y + 1; r < min(y+4, rows); r++ {
		if hintIn(span(s.Line(r), left, left+width), hint) {
			hy = r
			break
		}
	}
	if hy < 0 {
		t.Fatalf("no %q under %q\n%s", hint, message, term.Snapshot())
	}
	hline := s.Line(hy)
	shown := hint
	if k, l, ok := strings.Cut(hint, " "); ok && !strings.Contains(hline, hint) {
		shown = k + "  " + l
	}
	hstart := runeCol(hline, shown)
	if d := hstart + len(shown)/2 - (left + width/2); d < -1 || d > 1 {
		t.Errorf("the hint %q is centred on column %d, the body's middle is %d\n%s", hint, hstart+len(shown)/2, left+width/2, term.Snapshot())
	}
}

func checkWhichKey(t *testing.T, term *tuitest.Terminal, wide bool) {
	t.Helper()
	s := term.Screen()
	text := s.Text()
	if strings.Contains(text, "...") {
		t.Errorf("which-key still marks submenus with a trailing ...\n%s", term.Snapshot())
	}
	if strings.Contains(text, " more") {
		t.Errorf("which-key left keys out\n%s", term.Snapshot())
	}
	for _, sub := range []string{"Workspace", "Minimize", "Window", "Layout", "Tape", "Debug"} {
		marked := false
		_, rows := s.Size()
		for y := range rows {
			line := s.Line(y)
			at := strings.Index(line, sub)
			if at >= 0 && strings.Contains(line[at:], "›") && !strings.Contains(line, "+"+sub) {
				marked = true
				break
			}
		}
		if !marked {
			t.Errorf("which-key does not mark the %s submenu with the chevron\n%s", sub, term.Snapshot())
		}
	}
	top := rowWith(s, "prefix")
	_, rows := s.Size()
	rule := []rune(s.Line(top + 1))
	x0 := slices.Index(rule, '─')
	x1 := x0
	for x0 >= 0 && x1+1 < len(rule) && rule[x1+1] == '─' {
		x1++
	}
	if x0 < 0 {
		x0 = runeCol(s.Line(top), "prefix")
		cols, _ := s.Size()
		ground := s.Cell(x0, top).Bg
		for x1 = x0; x1+1 < cols && s.Cell(x1+1, top).Bg == ground; x1++ {
		}
	}
	bottom, blank := top, 0
	for y := top + 2; y < rows && x0 >= 0 && blank < 2; y++ {
		line := []rune(s.Line(y))
		end := min(x1+1, len(line))
		if x0 >= end || strings.TrimFunc(string(line[x0:end]), func(r rune) bool { return r == ' ' || r >= '─' && r <= '╿' }) == "" {
			blank++
			continue
		}
		bottom, blank = y, 0
	}
	height := bottom - (top + 2)
	if wide && height > 18 {
		t.Errorf("which-key takes %d rows at 120 columns, want at most 18\n%s", height, term.Snapshot())
	}
	headings := []string{"Windows", "Panes", "Sessions", "Modes", "Menus", "Tools"}
	shared := false
	for y := top; y <= bottom && !shared; y++ {
		n := 0
		for _, h := range headings {
			if strings.Contains(s.Line(y), h+" ") {
				n++
			}
		}
		shared = n >= 2
	}
	if !shared {
		t.Errorf("no two which-key headings share a row: the sections are not in columns\n%s", term.Snapshot())
	}
}

var lightSlots = map[uint8]bool{2: true, 3: true, 6: true, 7: true, 10: true, 11: true, 14: true, 15: true}

func cellGround(c tuitest.Cell) tuitest.Color {
	if c.Reverse {
		return c.Fg
	}
	return c.Bg
}

func checkSlotInk(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	s := term.Screen()
	row := rowWith(s, prefixPillIcon)
	if row < 0 {
		t.Fatalf("no armed-leader pill on screen\n%s", term.Snapshot())
	}
	col := cellColumnOf(s, row, prefixPillIcon)
	if c := cellGround(s.Cell(col, row)); c.Kind != tuitest.ColorIndexed || c.Index >= 16 {
		t.Fatalf("the armed-leader pill's ground is %+v, want a slot at 16 colours\n%s", c, term.SnapshotStyled())
	}
	cols, rows := s.Size()
	for y := range rows {
		for x := range cols {
			c := s.Cell(x, y)
			if c.Content == "" || c.Content == " " || c.Reverse {
				continue
			}
			if c.Bg.Kind == tuitest.ColorIndexed && lightSlots[c.Bg.Index] &&
				c.Fg.Kind == tuitest.ColorIndexed && lightSlots[c.Fg.Index] {
				t.Fatalf("%q at (%d,%d) is slot %d on slot %d: light ink on a light ground\n%s",
					c.Content, x, y, c.Fg.Index, c.Bg.Index, term.SnapshotStyled())
			}
		}
	}
}

func checkWhichKeyFramed(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	s := term.Screen()
	y := rowWith(s, "prefix")
	if y < 1 {
		t.Fatalf("no which-key title on screen\n%s", term.Snapshot())
	}
	title := []rune(s.Line(y))
	x := runeCol(s.Line(y), "prefix")
	above := []rune(s.Line(y - 1))
	if x < 2 || x-2 >= len(above) || above[x-2] != '╭' {
		t.Errorf("the which-key panel has no frame at 16 colours\n%s", term.Snapshot())
		return
	}
	if !strings.ContainsRune(string(above[x-2:]), '╮') {
		t.Errorf("the which-key frame has no top-right corner\n%s", term.Snapshot())
	}
	if title[x-2] != '│' {
		t.Errorf("the which-key title row has no left wall\n%s", term.Snapshot())
	}
}

// TestHintFootersShortenInTiers opens go-to on the sessions (ctrl+b S) on
// screens too narrow for its footer and holds the footer to one row,
// shortened in the documented order: modifiers first (ctrl+r is ^r), then the
// hints of least weight as a whole, and "esc close" always keeps its label.
//
// The footer is "↵ go   @ # ! filter   ctrl+r rename   ctrl+d delete   esc
// close" with each key in a chip, 73 cells. At 58 columns the panel's body is
// 54 wide: the short modifiers and dropping "^d delete" are enough. At 50 and
// 46 "^r rename" goes too.
//
// How this could pass wrongly, written down first:
//   - The footer could be read off a stale frame: it is read once go-to's
//     own session row is drawn.
//   - A wrapped second footer row could be missed: the row under the footer
//     is required to hold none of the hint keys.
//
// Negative control (NEGATIVE_CONTROLS.md): with footerRows wrapping as it did,
// the 58-column case fails on the footer taking two rows and on "ctrl+r"
// never becoming "^r".
func TestHintFootersShortenInTiers(t *testing.T) {
	cases := []struct {
		cols       int
		want, gone []string
	}{
		{cols: 58, want: []string{"^r rename", "esc close"}, gone: []string{"ctrl+", "^d"}},
		{cols: 50, want: []string{"@ # ! filter", "esc close"}, gone: []string{"ctrl+", "^d", "^r"}},
		{cols: 46, want: []string{"@ # ! filter", "esc close"}, gone: []string{"ctrl+", "^d", "^r"}},
	}
	for _, c := range cases {
		t.Run(itoa(c.cols)+"cols", func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			if out, err := tuiosCLI(t, base, "new", "e2e-hints", "--detach"); err != nil {
				t.Fatalf("create session: %v\n%s", err, out)
			}
			term := startIn(t, base, startOpts{cols: c.cols, rows: 24, args: []string{"attach", "e2e-hints"}})
			if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) >= 1 }, bootTimeout); err != nil {
				t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
			}
			sendKeys(t, term, tuitest.Ctrl('b'), "S")
			waitScreen(t, term, "go-to never opened on the sessions", "Go to", "e2e-hi", "esc close")
			if err := term.WaitStable(uiTimeout); err != nil {
				t.Fatalf("the screen never settled: %v", err)
			}
			dir := artifactDir(t)
			saveArtifact(t, term, dir, "switcher")
			s := term.Screen()
			savePNG(t, s, hostPalette(t, ""), dir, "switcher")

			y := rowWith(s, "esc close")
			_, rows := s.Size()
			for r := rows - 1; r > y; r-- {
				if hintIn(s.Line(r), "esc close") {
					y = r
					break
				}
			}
			footer := s.Line(y)
			for _, w := range c.want {
				if !hintIn(footer, w) {
					t.Errorf("the footer %q does not hold %q\n%s", footer, w, term.Snapshot())
				}
			}
			for _, g := range c.gone {
				if strings.Contains(footer, g) {
					t.Errorf("the footer %q still holds %q\n%s", footer, g, term.Snapshot())
				}
			}
			if y+1 < rows {
				next := s.Line(y + 1)
				for _, k := range []string{"esc", "^d", "ctrl+d", "close", "delete"} {
					if strings.Contains(next, k) {
						t.Errorf("the footer wrapped onto a second row: %q\n%s", next, term.Snapshot())
					}
				}
			}
		})
	}
}
