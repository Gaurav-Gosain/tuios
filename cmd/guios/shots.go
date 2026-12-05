package main

import (
	"encoding/json"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

type paneShot struct {
	lines   [][]rune
	styles  [][]cellStyle
	raw     []byte
	dark    bool
	at      time.Time
	loading bool
}

const shotRows = 40

func (a *App) shot(sid, pane string, maxAge time.Duration) *paneShot {
	if a.shots == nil {
		a.shots = map[string]*paneShot{}
	}
	sh := a.shots[pane]
	if sh == nil {
		sh = &paneShot{}
		a.shots[pane] = sh
	}
	if sh.loading || !sh.at.IsZero() && time.Since(sh.at) < maxAge {
		return sh
	}
	sh.loading = true
	a.verbOn(sid, "capture-pane", map[string]any{"window": pane, "styled": true, "lines": shotRows}, func(raw json.RawMessage, err error) {
		sh.loading, sh.at = false, time.Now()
		var res struct {
			Content string `json:"content"`
		}
		if err != nil || json.Unmarshal(raw, &res) != nil {
			return
		}
		sh.raw = []byte(res.Content)
		sh.lines, sh.styles = nil, nil
		if a.win != nil {
			a.win.Invalidate()
		}
	})
	return sh
}

func (a *App) dropShots() { a.shots = nil }

func (a *App) shotView(c *ui.Context, pal *palette, sh *paneShot, size float32) ui.Element {
	light, dark := a.termThemes()
	th := light
	if pal.dark {
		th = dark
	}
	if sh.lines == nil && len(sh.raw) > 0 || sh.dark != pal.dark {
		sh.lines, sh.styles = styledLines(sh.raw, th)
		sh.dark = pal.dark
	}
	rowH := size * 1.3
	box := ui.Column(c.Key("shot")).Grow(1).MinHeight(0).MinWidth(0).Clip().Background(th.Background).Padding(6, 8).Justify(ui.End)
	box.Children(func() {
		lines := sh.lines
		for len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
			lines = lines[:len(lines)-1]
		}
		for y := range lines {
			row, st := lines[y], sh.styles[y]
			var spans []ui.Span
			for x := 0; x < len(row); {
				cs := st[x]
				end := x + 1
				for end < len(row) && st[end] == cs {
					end++
				}
				spans = append(spans, cs.span(string(row[x:end]), th.Foreground, th.Background))
				x = end
			}
			if len(spans) == 0 {
				spans = []ui.Span{{Text: " "}}
			}
			ui.RichText(c, spans...).Font(a.termFamily()).FontSize(size).TextColor(th.Foreground).Height(rowH).NoWrap().Shrink(0)
		}
	})
	return box
}
