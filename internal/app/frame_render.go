package app

import (
	kcell "tuios.dev/cell"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/charmbracelet/x/ansi"
)

var resetHyperlink = ansi.ResetHyperlink()

type frameRenderer struct {
	out  []byte
	line cellconv.Renderer
}

func (r *frameRenderer) render(b *kcell.Buffer) string {
	if r.line.Link == nil {
		r.line.Link = vt.SetHostHyperlink
	}
	out := r.out[:0]
	for y := range b.H {
		start := len(out)
		out = r.line.AppendLine(out, b.Tab, b.Row(y))
		out = trimLineRight(out, start)
		if y < b.H-1 {
			out = append(out, '\n')
		}
	}
	r.out = out
	return string(out)
}

func trimLineRight(out []byte, start int) []byte {
	end := len(out)
	hasCR := end > start && out[end-1] == '\r'
	if hasCR {
		end--
	}
	for end > start && out[end-1] == ' ' {
		end--
	}
	if hasCR {
		out[end] = '\r'
		end++
	}
	return out[:end]
}
