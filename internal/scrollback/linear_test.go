package scrollback

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

func slowJSON(output string) []string {
	var found []string
	runes := []rune(output)
	for i := 0; i < len(runes); i++ {
		open, end := runes[i], '}'
		if open == '[' {
			end = ']'
		} else if open != '{' {
			continue
		}
		depth, inStr, escaped := 0, false, false
		for j := i; j < len(runes); j++ {
			switch ch := runes[j]; {
			case escaped:
				escaped = false
			case ch == '\\' && inStr:
				escaped = true
			case ch == '"':
				inStr = !inStr
			case inStr:
			case ch == open:
				depth++
			case ch == end:
				depth--
			}
			if depth == 0 {
				if raw := string(runes[i : j+1]); json.Valid([]byte(raw)) {
					found = append(found, raw)
					i = j
				}
				break
			}
		}
	}
	return found
}

// TestFindersMatchASlowSearch: the JSON and the paths in random output are the
// ones that a search from every character finds.
func TestFindersMatchASlowSearch(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	parts := []string{
		"{", "}", "[", "]", "\"", "\\", ":", ",", " ", "\n", "\t", "\f", "1", "-2.5e3", "true", "null", "\"a\"", "\"a\":", "{\"a\":1}", "[1, 2]", "[]", "{}",
		"\"b]\"", "\"\xff\"", "\"c}\\\"\"", "word", "é", "\xff", "/", "/usr/bin", "./a/b.go:12:3", "../x", "http://h/p?q", "https://", "https", ".", "'", "<", ">", ":7", "a/b", "\xc2\xa0", "\v",
	}
	objects, paths := 0, 0
	for range 30000 {
		var b strings.Builder
		for range r.IntN(24) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		out := b.String()
		var got []string
		for _, j := range ExtractJSON(out) {
			got = append(got, j.Raw)
		}
		want := slowJSON(out)
		if !slices.Equal(got, want) {
			t.Fatalf("in %q the JSON is %q, want %q", out, got, want)
		}
		objects += len(want)
		wantPaths := pathRegex().FindAllString(out, -1)
		if gotPaths := pathsIn(out); !slices.Equal(gotPaths, wantPaths) {
			t.Fatalf("in %q the paths are %q, want %q", out, gotPaths, wantPaths)
		}
		paths += len(wantPaths)
	}
	if objects < 5000 || paths < 5000 {
		t.Fatalf("%d JSON values and %d paths prove little", objects, paths)
	}
}

func cellText(cells []uv.Cell, whole bool) string {
	var sb strings.Builder
	covered := 0
	for _, cell := range cells {
		if covered > 0 {
			covered--
			if cell.Content == "" {
				continue
			}
		}
		if cell.Content == "" {
			cell.Content = " "
		} else {
			covered = max(cell.Width-1, 0)
		}
		sb.WriteString(vt.CellText(cell.Content))
	}
	if whole {
		return sb.String()
	}
	return strings.TrimRightFunc(sb.String(), unicode.IsSpace)
}

func cellStyled(cells []uv.Cell) string {
	var sb strings.Builder
	covered := 0
	for i := range cells {
		content := cells[i].Content
		if covered > 0 {
			covered--
			if content == "" {
				continue
			}
		}
		covered = max(cells[i].Width-1, 0)
		if content == "" {
			content = " "
		}
		sb.WriteString(buildCellANSI(&cells[i]) + content + "\x1b[0m")
	}
	return sb.String()
}

func inkOn(line string) string {
	em := vt.NewEmulator(400, 1)
	_, _ = em.Write([]byte(line))
	var b strings.Builder
	for x := range 400 {
		if c := em.CellAt(x, 0); c != nil {
			fmt.Fprintf(&b, "%s|%v|%v|%d;", strings.TrimSpace(c.Content), c.Style.Fg, c.Style.Bg, c.Style.Attrs)
		}
	}
	return b.String()
}

// TestLinesReadTogetherMatchTheCells: the text and the styles of a range of
// random rows, in the history and on the screen, are those of each cell.
func TestLinesReadTogetherMatchTheCells(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	parts := []string{
		"word", " ", "   ", "界", "é", "\x1b[31m", "\x1b[1m", "\x1b[7;44m", "\x1b[m", "\x1b[38;2;1;2;3m", "\x1b[4m",
		"\r\n", "\r\n\r\n", "\x1b[10C", strings.Repeat("long ", 9),
	}
	for range 300 {
		em := vt.NewEmulator(40, 8)
		for range 40 + r.IntN(200) {
			_, _ = em.Write([]byte(parts[r.IntN(len(parts))]))
		}
		total := em.ScrollbackLen() + em.Height()
		from := r.IntN(total) - 1
		to := min(from+r.IntN(30), total-1)
		text, styled := extractLines(em, from, to)
		var want, wantStyled strings.Builder
		for i := from; i <= to; i++ {
			cells := rowCells(em, i)
			wraps, padded := false, false
			if i < to {
				wraps, padded = rowWraps(em, i)
			}
			if wraps && padded && len(cells) > 0 {
				cells = cells[:len(cells)-1]
			}
			want.WriteString(cellText(cells, wraps))
			for !wraps && len(cells) > 0 && strings.TrimSpace(cells[len(cells)-1].Content) == "" {
				cells = cells[:len(cells)-1]
			}
			wantStyled.WriteString(cellStyled(cells))
			if i < to && !wraps {
				want.WriteByte('\n')
				wantStyled.WriteByte('\n')
			}
		}
		if text != strings.TrimRight(want.String(), "\n ") {
			t.Fatalf("rows %d to %d are %q, want %q", from, to, text, want.String())
		}
		got, wanted := strings.Split(styled, "\n"), strings.Split(strings.TrimRight(wantStyled.String(), "\n "), "\n")
		if len(got) != len(wanted) {
			t.Fatalf("rows %d to %d make %d styled lines, want %d", from, to, len(got), len(wanted))
		}
		for i := range got {
			if g, w := inkOn(got[i]), inkOn(wanted[i]); g != w {
				t.Fatalf("rows %d to %d, line %d: %q shows other cells than %q", from, to, i, got[i], wanted[i])
			}
		}
	}
}
