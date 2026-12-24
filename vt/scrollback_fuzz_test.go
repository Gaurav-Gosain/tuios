package vt

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt/vtgen"
)

type plainRow struct {
	cells uv.Line
	flags rowFlag
}

type plainRing struct {
	rows    []plainRow
	limit   int
	base    int64
	dropped int
}

func (p *plainRing) push(cells uv.Line) {
	if len(cells) == 0 {
		return
	}
	p.rows = append(p.rows, plainRow{cells: cells})
	p.trim()
}

func (p *plainRing) trim() {
	if n := len(p.rows) - p.limit; n > 0 {
		p.drop(n)
	}
}

func (p *plainRing) drop(n int) {
	p.rows = p.rows[n:]
	p.base += int64(n)
	p.dropped += n
}

var ringTexts = []string{"a", " ", "~", "é", "漢", "🇬🇧", "e\u0301", "", "\x00", "\xff", "\xfb", "�", "\u202e"}

var ringStyles = []uv.Style{
	{},
	{},
	{Fg: ansi.BasicColor(3)},
	{Bg: ansi.IndexedColor(200), Attrs: uv.AttrBold},
	{Fg: ansi.RGBColor{R: 1, G: 2, B: 3}, UnderlineColor: color.RGBA{R: 9, A: 255}, Underline: uv.UnderlineCurly},
	{Bg: color.RGBA{R: 9, G: 8, B: 7, A: 128}},
}

var ringRowLinks = []uv.Link{
	{}, {}, {},
	{URL: "https://example.test/a"},
	{URL: "https://example.test/a", Params: "id=1"},
	{URL: "https://example.test/b"},
}

func ringRow(r *rand.Rand, width, kind int) uv.Line {
	row := make(uv.Line, width)
	for x := range row {
		row[x] = uv.EmptyCell
	}
	used := r.IntN(width + 1)
	var style uv.Style
	var link uv.Link
	for x := range used {
		switch kind % 4 {
		case 0:
			row[x].Content = "line of a build log "[x%20 : x%20+1]
			continue
		case 1:
			row[x].Content = string(rune('!' + r.IntN(94)))
			continue
		case 2:
			if r.IntN(8) != 0 {
				row[x] = uv.Cell{Content: "x", Width: 1, Style: style, Link: link}
				continue
			}
		}
		style, link = ringStyles[r.IntN(len(ringStyles))], ringRowLinks[r.IntN(len(ringRowLinks))]
		row[x] = uv.Cell{Content: ringTexts[r.IntN(len(ringTexts))], Width: r.IntN(3), Style: style, Link: link}
	}
	return row
}

func diffRow(got, want uv.Line) error {
	if len(got) != len(want) {
		return fmt.Errorf("%d cells, want %d", len(got), len(want))
	}
	for x := range want {
		if got[x] != want[x] {
			return fmt.Errorf("cell %d is %#v, want %#v", x, got[x], want[x])
		}
	}
	return nil
}

func diffText(width int, got []TextCell, want uv.Line) error {
	if width != len(want) || len(got) > width {
		return fmt.Errorf("%d text cells of %d, want %d", len(got), width, len(want))
	}
	for x := range want {
		text, w := " ", 1
		if x < len(got) {
			text, w = string(got[x].Content), got[x].Width
		}
		if text != want[x].Content || w != want[x].Width {
			return fmt.Errorf("text cell %d is %q of %d, want %q of %d", x, text, w, want[x].Content, want[x].Width)
		}
	}
	return nil
}

type heldRows struct {
	copy *ScrollbackCopy
	rows []plainRow
}

func (h heldRows) check() error {
	if h.copy.Len() != len(h.rows) {
		return fmt.Errorf("a copy holds %d rows, want %d", h.copy.Len(), len(h.rows))
	}
	var err error
	seen := 0
	h.copy.Rows(0, len(h.rows), func(i int, line uv.Line) bool {
		seen++
		if err = diffRow(line, h.rows[i].cells); err != nil {
			err = fmt.Errorf("row %d of a copy: %w", i, err)
		}
		if h.copy.Wrapped(i) != (h.rows[i].flags&rowWrapped != 0) || h.copy.Padded(i) != (h.rows[i].flags&rowPadded != 0) {
			err = fmt.Errorf("row %d of a copy has other flags", i)
		}
		return err == nil
	})
	if err == nil && seen != len(h.rows) {
		err = fmt.Errorf("a copy gave %d rows of %d", seen, len(h.rows))
	}
	return err
}

func (p *plainRing) check(sb *Scrollback, from, end int) error {
	if sb.Len() != len(p.rows) || sb.Base() != p.base {
		return fmt.Errorf("%d rows from number %d, want %d from %d", sb.Len(), sb.Base(), len(p.rows), p.base)
	}
	from, end = max(from, 0), min(end, len(p.rows))
	want := max(end-from, 0)
	var err error
	seen := 0
	sb.eachRow(from, end, func(i int, line uv.Line) bool {
		seen++
		if err = diffRow(line, p.rows[i].cells); err != nil {
			err = fmt.Errorf("row %d: %w", i, err)
		} else if sb.lineFlags(i) != p.rows[i].flags {
			err = fmt.Errorf("row %d has flags %b, want %b", i, sb.lineFlags(i), p.rows[i].flags)
		}
		return err == nil
	})
	if err == nil && seen != want {
		err = fmt.Errorf("a walk gave %d rows of %d", seen, want)
	}
	if err != nil {
		return err
	}
	seen = 0
	sb.eachText(from, end, func(i, width int, cells []TextCell) bool {
		seen++
		if err = diffText(width, cells, p.rows[i].cells); err != nil {
			err = fmt.Errorf("row %d: %w", i, err)
		}
		return err == nil
	})
	if err == nil && seen != want {
		err = fmt.Errorf("a text walk gave %d rows of %d", seen, want)
	}
	return err
}

func scrollbackAgainstPlain(data []byte) (err error) {
	next := func() int {
		if len(data) == 0 {
			return 0
		}
		b := data[0]
		data = data[1:]
		return int(b)
	}
	limit := 1 + next()*8
	r := rand.New(rand.NewPCG(uint64(limit), 1))
	sb := NewScrollback(limit)
	plain := &plainRing{limit: limit}
	dropped := 0
	sb.SetOnTrim(func(n int) { dropped += n })
	var held []heldRows
	kept := map[int]uv.Line{}
	var keptWant []uv.Line

	for step := 0; len(data) > 0 && step < 48; step++ {
		op, a := next(), next()
		at := 0
		if n := sb.Len(); n > 0 {
			at = (a * 7) % n
		}
		switch op % 14 {
		case 0, 1, 2, 3:
			kind, width := next(), 1+next()%90
			for range 1 + a*3 {
				row := ringRow(r, width, kind)
				sb.PushLine(row)
				plain.push(row)
			}
		case 4:
			sb.PushBlankLine(a)
			row := make(uv.Line, a)
			for x := range row {
				row[x] = uv.EmptyCell
			}
			plain.push(row)
		case 5:
			sb.truncate(at)
			plain.rows = plain.rows[:at]
		case 6:
			sb.SetMaxLines(1 + a*8)
			plain.limit = 1 + a*8
			plain.trim()
		case 7:
			sb.Clear()
			plain.drop(len(plain.rows))
		case 8:
			sb.SetBase(int64(a))
			plain.base = int64(a)
		case 9:
			f := rowFlag(next()) & (rowWrapped | rowPadded)
			sb.markNewest(f)
			if n := len(plain.rows); n > 0 {
				plain.rows[n-1].flags = f
			}
		case 10:
			sb.setPadded(at)
			if len(plain.rows) > 0 {
				plain.rows[at].flags |= rowPadded
			}
		case 11:
			for i := at; i < min(at+40, sb.Len()); i += 1 + a%5 {
				line := sb.Line(i)
				if err := diffRow(line, plain.rows[i].cells); err != nil {
					return fmt.Errorf("step %d: read of row %d: %w", step, i, err)
				}
				kept[len(keptWant)] = line
				keptWant = append(keptWant, plain.rows[i].cells)
			}
		case 12:
			end := min(at+next()*8, sb.Len())
			h := heldRows{copy: sb.copyLines(at, end)}
			if at < end {
				h.rows = append(h.rows, plain.rows[at:end]...)
			}
			held = append(held, h)
		case 13:
			end := min(at+next()*4, sb.Len())
			rows := sb.decodeUVRows(at, end)
			if len(rows) != max(end-at, 0) {
				return fmt.Errorf("step %d: %d rows decoded of %d", step, len(rows), end-at)
			}
			for i, row := range rows {
				if err := diffRow(row.cells, plain.rows[at+i].cells); err != nil {
					return fmt.Errorf("step %d: decoded row %d: %w", step, at+i, err)
				}
			}
		}
		if dropped != plain.dropped {
			return fmt.Errorf("step %d (%d): %d rows reported as dropped, want %d", step, op%14, dropped, plain.dropped)
		}
		for _, from := range []int{at, sb.Len() - 16} {
			if err := plain.check(sb, from, from+16); err != nil {
				return fmt.Errorf("step %d (%d): %w", step, op%14, err)
			}
		}
	}
	if err := plain.check(sb, 0, sb.Len()); err != nil {
		return err
	}
	for _, h := range held {
		if err := h.check(); err != nil {
			return err
		}
	}
	for i, want := range keptWant {
		if err := diffRow(kept[i], want); err != nil {
			return fmt.Errorf("a row a reader holds changed: %w", err)
		}
	}
	return nil
}

// FuzzScrollbackMatchesPlainRows runs one list of operations on the packed
// history and on a plain slice of rows. Both must hold the same cells, styles,
// links, flags and row numbers after each push, trim, cut, clear and change of
// limit, also in the chunks that are compressed, and a copy or a row that a
// reader took must stay as it was.
func FuzzScrollbackMatchesPlainRows(f *testing.F) {
	f.Add([]byte{255, 0, 255, 0, 80, 1, 255, 2, 60, 12, 10, 60, 11, 30, 5, 60, 0, 200, 1, 40, 13, 20, 100, 12, 2, 255, 7, 0, 3, 255, 0, 80, 11, 30, 6, 20})
	f.Add([]byte{255, 0, 255, 3, 30, 1, 255, 3, 30, 12, 200, 40, 9, 0, 1, 10, 200, 5, 207, 0, 100, 1, 50, 8, 44, 2, 255, 0, 90, 11, 5})
	f.Add([]byte{90, 0, 255, 0, 70, 0, 255, 1, 70, 11, 8, 0, 3, 0, 70, 11, 8, 4, 12, 6, 120, 0, 255, 0, 40, 6, 1})
	f.Add([]byte{255, 0, 255, 0, 80, 0, 255, 1, 60, 11, 5, 0, 255, 2, 50, 11, 5, 0, 90, 1, 30, 11, 5})
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := scrollbackAgainstPlain(data); err != nil {
			t.Fatal(err)
		}
	})
}

func diffHistory(a, b *Emulator) error {
	if x, y := a.Scrollback(), b.Scrollback(); x.Len() != y.Len() || x.Base() != y.Base() {
		return fmt.Errorf("the history is %d rows from %d, and %d from %d with no compression", x.Len(), x.Base(), y.Len(), y.Base())
	}
	for i := range a.ScrollbackLen() {
		if err := diffRow(a.ScrollbackLine(i), b.ScrollbackLine(i)); err != nil {
			return fmt.Errorf("history row %d: %w", i, err)
		}
		if x, y := a.Scrollback().lineFlags(i), b.Scrollback().lineFlags(i); x != y {
			return fmt.Errorf("history row %d has flags %b, and %b with no compression", i, x, y)
		}
	}
	var x, y strings.Builder
	a.AppendScrollbackText(&x)
	b.AppendScrollbackText(&y)
	if x.String() != y.String() {
		return fmt.Errorf("the history text differs")
	}
	if a.Render() != b.Render() {
		return fmt.Errorf("the screens differ:\n%s\n\n%s", a.String(), b.String())
	}
	if a.CursorPosition() != b.CursorPosition() {
		return fmt.Errorf("the cursor is at %v, and at %v with no compression", a.CursorPosition(), b.CursorPosition())
	}
	return nil
}

func historyScript(data []byte) vtgen.Script {
	r := rand.New(rand.NewPCG(uint64(len(data)), 7))
	for _, c := range data {
		r = rand.New(rand.NewPCG(r.Uint64(), uint64(c)))
	}
	script := vtgen.FromBytes(data).Script(40)
	var out vtgen.Script
	for i, seq := range script {
		if i%10 == 0 {
			lines := r.IntN(700)
			width := 1 + r.IntN(70)
			var b strings.Builder
			for n := range lines {
				fmt.Fprintf(&b, "%d ", n)
				if r.IntN(9) == 0 {
					fmt.Fprintf(&b, "\x1b[3%dm", r.IntN(9))
				}
				b.WriteString(strings.Repeat("word 漢 ", 1+r.IntN(width)/8))
				b.WriteString("\r\n")
			}
			out = append(out, vtgen.Seq{Kind: "text", Bytes: b.String(), Desc: fmt.Sprintf("%d lines", lines)})
		}
		out = append(out, seq)
	}
	return out
}

func compressionIsInvisible(s vtgen.Script) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	packed, raw := NewEmulator(40, 12), NewEmulator(40, 12)
	for i, seq := range s {
		for _, e := range []*Emulator{packed, raw} {
			if seq.Kind == "resize" {
				e.Resize(seq.Cols, seq.Rows)
			} else {
				_, _ = e.WriteString(seq.Bytes)
			}
		}
		sb := raw.Scrollback()
		for c := range sb.chunks {
			sb.chunks[c].decompressInPlace()
		}
		if n := packed.ScrollbackLen(); n > 0 {
			_ = packed.ScrollbackLine(i * 37 % n)
		}
	}
	return diffHistory(packed, raw)
}

// FuzzHistoryCompressionIsInvisible writes one script to two emulators. One
// keeps every history chunk uncompressed. The history, its text, the screen
// and the cursor must be the same in both at the end.
func FuzzHistoryCompressionIsInvisible(f *testing.F) {
	for _, seed := range []string{"", "tuios", "the quick brown fox", "\x01\x02\x03", "\xe4\xb8\x96"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		script := historyScript(data)
		if err := compressionIsInvisible(script); err != nil {
			small := vtgen.Shrink(script, func(s vtgen.Script) bool { return compressionIsInvisible(s) != nil })
			t.Fatalf("%v\n\nreduced to %d steps, %v:\n%s", err, len(small), compressionIsInvisible(small), small)
		}
	})
}
