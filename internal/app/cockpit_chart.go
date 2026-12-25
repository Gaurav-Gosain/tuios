package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/agentchart"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/tmldraw"
	"tuios.dev/plot"
)

const (
	ckChartRows = 20
	ckChartAll  = 400
)

func ckChartOf(en, res *threadEntry) *agentchart.Chart {
	if en.Kind != "tool_call" || en.Status != "ok" || !agentchart.IsCall(en.Tool) {
		return nil
	}
	return agentchart.Pick(en.Chart, res.Chart)
}

func ckChartLines(l ckLook, c *agentchart.Chart, code string, width int, all bool) []ckLine {
	rows := ckChartRows
	if all {
		rows = ckChartAll
	}
	g, cut := c.Draw(max(width-4, 8), rows, l.ascii || (c.Form == agentchart.Line || c.Stacked) && l.pal.Depth == chromekit.Depth16)
	pal := tmldraw.Palette(l.pal, false)
	ls := make([]ckLine, g.H+2, g.H+4)
	for y := range g.H {
		ln := &ls[y+1]
		ln.indent, ln.code = 2, code
		var last plot.Role
		for x, c := range g.Cells[y*g.W : (y+1)*g.W] {
			if c.Text == "" && c.Width > 0 {
				c.Text = " "
			}
			if x > 0 && (c.Text == " " || c.Width == 0 || c.Role == last) {
				ln.segs[len(ln.segs)-1].t += c.Text
				continue
			}
			last = c.Role
			s := ckSeg{t: c.Text, fg: pal.Color(string(c.Role))}
			if c.Bold {
				s.attrs = ckBold
			}
			ln.segs = append(ln.segs, s)
		}
	}
	if cut {
		ls = append(ls, ckLine{indent: 2, segs: []ckSeg{{t: "Some are hidden.   e expand all", fg: l.pal.FgMute}}}, ckLine{})
	}
	return ls
}
