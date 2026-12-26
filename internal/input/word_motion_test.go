package input

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
)

type wordGrid struct {
	terminal.CopyGrid
	line   uv.Line
	offset int
}

func (g *wordGrid) LastContentCol() int        { return len(g.line) - 1 }
func (g *wordGrid) LastContentRow() int        { return 0 }
func (g *wordGrid) ViewHeight() int            { return 1 }
func (g *wordGrid) ScrollbackLen() int         { return 1 }
func (g *wordGrid) ScrollbackLine(int) uv.Line { return g.line }
func (g *wordGrid) SetScrollOffset(n int)      { g.offset = n }
func (g *wordGrid) Text() terminal.CopyText    { return wordText{line: g.line} }

type wordText struct {
	terminal.CopyText
	line uv.Line
}

func (t wordText) CellAt(x, _ int) *uv.Cell { return &t.line[x] }

func TestWordMotionBoundaries(t *testing.T) {
	for _, c := range []struct {
		action, text                        string
		from, count, offset, to, wantOffset int
	}{
		{config.ActionCopyModeWordForward, "aa.b c", 0, 1, 0, 2, 0},
		{config.ActionCopyModeWordForward, "aa.b c", 0, 2, 0, 3, 0},
		{config.ActionCopyModeBigWordForward, "aa.b c", 0, 1, 0, 5, 0},
		{config.ActionCopyModeWordBackward, "aa.b c", 5, 1, 0, 3, 0},
		{config.ActionCopyModeBigWordBackward, "aa.b c", 5, 1, 0, 0, 0},
		{config.ActionCopyModeWordEnd, "aa.b c", 0, 1, 0, 3, 0},
		{config.ActionCopyModeBigWordEnd, "aa.b c", 0, 1, 0, 3, 0},
		{config.ActionCopyModeWordEnd, "a b", 2, 1, 1, 0, 0},
		{config.ActionCopyModeWordBackward, "a b", 0, 1, 0, 0, 0},
		{config.ActionCopyModeBigWordBackward, "a b", 0, 1, 1, 2, 1},
		{config.ActionCopyModeWordForward, "a b", 2, 1, 1, 2, 0},
		{config.ActionCopyModeWordEnd, "ab_b", 0, 1, 0, 1, 0},
		{config.ActionCopyModeBigWordEnd, "ab_b", 0, 1, 0, 3, 0},
		{config.ActionCopyModeWordForward, "a_b", 0, 1, 0, 2, 0},
		{config.ActionCopyModeBigWordForward, "a_b c", 0, 1, 0, 4, 0},
		{config.ActionCopyModeWordForward, strings.Repeat("x", 1005), 0, 1, 0, 1000, 0},
	} {
		g := &wordGrid{offset: c.offset}
		for _, r := range c.text {
			cell := uv.Cell{Content: string(r), Width: 1}
			if r == '_' {
				cell = uv.Cell{}
			}
			g.line = append(g.line, cell)
		}
		cm := &terminal.CopyMode{CursorX: c.from, ScrollOffset: c.offset}
		copyMotions[c.action](cm, g, c.count)
		if cm.CursorX != c.to || cm.ScrollOffset != c.wantOffset || g.offset != c.wantOffset {
			t.Errorf("%s from %d in %.16q: column %d, offsets %d and %d, want %d and %d", c.action, c.from, c.text, cm.CursorX, cm.ScrollOffset, g.offset, c.to, c.wantOffset)
		}
	}
}
