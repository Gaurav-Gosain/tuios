package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
	"testing"
)

func TestAgentsCopyStartsInsideWideGlyph(t *testing.T) {
	rows := []ckCopyRow{{cells: []uv.Cell{{Content: "界", Width: 2}, {}, {Content: "x", Width: 1}}}}
	for _, block := range []bool{false, true} {
		got := ckCopyRowsText(rows, 3, terminal.Position{X: 1}, terminal.Position{X: 2}, false, block)
		if got != "界x" {
			t.Errorf("block %v copied %q", block, got)
		}
	}
}
