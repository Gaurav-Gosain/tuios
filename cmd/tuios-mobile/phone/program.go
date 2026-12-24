//go:build mygo0

package phone

import (
	"strconv"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"tuios.dev/progstatus"
)

type program struct {
	state, text string
	pct         int
}

func programOf(list []map[string]any) (program, bool) {
	recs := make([]progstatus.Record, len(list))
	for i, m := range list {
		id, _ := m["id"].(string)
		st, _ := m["state"].(string)
		at, _ := m["at"].(float64)
		recs[i] = progstatus.Record{ID: id, State: progstatus.State(st), Seq: uint64(at)}
	}
	best, ok := progstatus.Summary(recs)
	if !ok {
		return program{}, false
	}
	for _, m := range list {
		if id, _ := m["id"].(string); id != best.ID {
			continue
		}
		p := program{state: string(best.State), pct: -1}
		p.text, _ = m["msg"].(string)
		if p.text == "" {
			p.text, _ = m["title"].(string)
		}
		if v, ok := m["progress"].(float64); ok && v >= 0 && v <= 100 &&
			(best.State == progstatus.Working || best.State == progstatus.Blocked) {
			p.pct = int(v)
		}
		return p, true
	}
	return program{}, false
}

func (s *Style) progressBar(c *ui.Context, pct int) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
		ui.Box(c).Grow(1).Basis(0).Height(4).Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.Fill(r, s.Line2, 2)
			pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * float32(pct) / 100, H: r.H}, s.Work, 2)
		})
		s.Txt(c, strconv.Itoa(pct)+"%", s.Type.Meta, s.Text2).SingleLine()
	})
}
