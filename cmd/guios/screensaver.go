package main

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"
	tfx "github.com/Gaurav-Gosain/tuiffects"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	saverFPS  = 30
	saverFont = 13
)

type saverState struct {
	last    time.Time
	active  bool
	loading bool
	engine  *tfx.Engine
	effect  tfx.Effect
	name    string
	capture [][]tfx.InputCell
	cols    int
	rows    int
	stepAt  time.Time
	started int
}

func (a *App) startScreensaver() {
	if a.saver.active || a.saver.loading {
		return
	}
	a.saver.loading = true
	a.invalidate()
}

func (a *App) saverDue(now time.Time) (time.Duration, bool) {
	if !a.set.SaverOn || !a.loaded {
		return 0, false
	}
	if a.saver.last.IsZero() {
		a.saver.last = now
	}
	idle := time.Duration(max(a.set.SaverIdle, config.ScreensaverMinIdleMinutes)) * time.Minute
	return max(idle-now.Sub(a.saver.last), 0), true
}

func (a *App) anyPaneBusy() bool {
	for i := range a.st.Sessions {
		for _, p := range a.st.Sessions[i].Panes {
			if p.Running || p.Status == proto.Working || p.Status == proto.Waiting {
				return true
			}
		}
	}
	return false
}

func (a *App) saverView(c *ui.Context, pal *palette) {
	now := c.Now()
	if !a.saver.active && !a.saver.loading {
		due, on := a.saverDue(now)
		switch {
		case !on:
		case due > 0:
			c.After(due)
		case !a.set.SaverBusy && a.anyPaneBusy():
			a.saver.last = now
			c.After(time.Duration(max(a.set.SaverIdle, 1)) * time.Minute)
		default:
			a.saver.loading = true
		}
	}
	if a.saver.loading && a.saver.engine == nil && a.saver.cols == 0 {
		a.loadSaver(c)
	}
	if !a.saver.active {
		return
	}
	light, dark := a.termThemes()
	th := light
	if pal.dark {
		th = dark
	}
	if now.Sub(a.saver.stepAt) >= time.Second/saverFPS {
		a.saver.stepAt = now
		if !a.saver.effect.Advance(a.saver.engine) && !a.buildSaver() {
			a.stopScreensaver()
			return
		}
	}
	c.After(time.Second / saverFPS)
	rows := a.saver.engine.FrameRows()
	ui.Overlay(c.Key("saver"), func() {
		box := ui.Column(c.Key("saver-box")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(th.Background).
			Clip().Justify(ui.Center).AlignItems(ui.Center).Label(locales.SaverLabel(a.saver.name)).AutoFocus().Focusable()
		box.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputKeyDown, ui.InputText, ui.InputPointerDown:
				a.stopScreensaver()
				a.saver.last = time.Now()
				a.focusTerminal()
				a.invalidate()
			}
			return true
		})
		box.Children(func() {
			grid := ui.Column(c.Key("saver-grid")).Width(float32(a.saver.cols) * saverFont * 0.6).AlignItems(ui.Start).Shrink(0)
			grid.Children(func() {
				for y, row := range rows {
					var spans []ui.Span
					for x := 0; x < len(row); {
						fg, bg, bold := saverInk(row[x], th)
						var b strings.Builder
						end := x
						for end < len(row) {
							f2, b2, bo2 := saverInk(row[end], th)
							if f2 != fg || b2 != bg || bo2 != bold {
								break
							}
							if row[end] == nil || row[end].Symbol == "" {
								b.WriteByte(' ')
							} else {
								b.WriteString(row[end].Symbol)
							}
							end++
						}
						sp := ui.Span{Text: b.String(), Color: fg, Background: bg}
						if bold {
							sp.Weight = wSemibold
						}
						spans = append(spans, sp)
						x = end
					}
					if len(spans) == 0 {
						spans = []ui.Span{{Text: " "}}
					}
					ui.RichText(c.Key("saver-row"+itoa(y)), spans...).Font(a.termFamily()).FontSize(saverFont).TextColor(th.Foreground).
						Height(saverFont * 1.3).NoWrap().Shrink(0)
				}
			})
		})
	})
}

func saverInk(v *tfx.CharacterVisual, th *terminal.Theme) (ui.Color, ui.Color, bool) {
	fg, bg := th.Foreground, ui.Transparent
	if v == nil {
		return fg, bg, false
	}
	if v.Colors.HasFg {
		fg = ui.RGB(v.Colors.Fg.R, v.Colors.Fg.G, v.Colors.Fg.B)
	}
	if v.Colors.HasBg {
		bg = ui.RGB(v.Colors.Bg.R, v.Colors.Bg.G, v.Colors.Bg.B)
	}
	return fg, bg, v.Bold
}

func (a *App) loadSaver(c *ui.Context) {
	ww, wh := c.Size()
	cols, rows := int(ww/(saverFont*0.6)), int(wh/(saverFont*1.3))
	if cols < 8 || rows < 4 {
		a.saver.loading = false
		a.toast(locales.SaverCannotStart())
		return
	}
	a.saver.cols, a.saver.rows = cols, rows
	s := a.session(a.selected)
	pane := ""
	if s != nil {
		pane = a.focusOf(s)
	}
	if s == nil || pane == "" {
		a.saverCapture(nil)
		return
	}
	a.verbOn(s.ID, "capture-pane", map[string]any{"window": pane, "styled": true, "lines": rows}, func(raw json.RawMessage, err error) {
		var res struct {
			Content string `json:"content"`
		}
		if err != nil || json.Unmarshal(raw, &res) != nil {
			a.saverCapture(nil)
			return
		}
		a.saverCapture([]byte(res.Content))
	})
}

func (a *App) saverCapture(raw []byte) {
	light, dark := a.termThemes()
	th := dark
	if a.lastPal != nil && !a.lastPal.dark {
		th = light
	}
	lines, styles := styledLines(raw, th)
	for len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines, styles = lines[:len(lines)-1], styles[:len(styles)-1]
	}
	if len(lines) > a.saver.rows {
		lines, styles = lines[len(lines)-a.saver.rows:], styles[len(styles)-a.saver.rows:]
	}
	capture := make([][]tfx.InputCell, a.saver.rows)
	for y := range capture {
		capture[y] = make([]tfx.InputCell, a.saver.cols)
	}
	wide := 0
	for _, line := range lines {
		wide = max(wide, len(strings.TrimRight(string(line), " ")))
	}
	top, left := (a.saver.rows-len(lines))/2, max(0, (a.saver.cols-wide)/2)
	for y, line := range lines {
		for x, r := range line {
			if left+x >= a.saver.cols {
				break
			}
			st := styles[y][x]
			cell := tfx.InputCell{Fg: tfxColor(st.fg), HasFg: true, Bold: st.bold}
			if r != ' ' {
				cell.Symbol = string(r)
			}
			if st.bg.A > 0 && st.bg != th.Background {
				cell.Bg, cell.HasBg = tfxColor(st.bg), true
			}
			capture[top+y][left+x] = cell
		}
	}
	a.saver.capture = capture
	if !a.buildSaver() {
		a.stopScreensaver()
		a.toast(locales.SaverCannotStart())
		return
	}
	a.saver.loading, a.saver.active = false, true
	a.saver.started++
	a.saver.stepAt = time.Time{}
	a.invalidate()
}

func tfxColor(c ui.Color) tfx.Color { return tfx.RGB(c.R, c.G, c.B) }

func (a *App) buildSaver() bool {
	name := a.set.SaverEffect
	if strings.HasPrefix(name, config.ScreensaverPluginPrefix) || name == "" {
		name = config.ScreensaverRandomEffect
	}
	if name == config.ScreensaverRandomEffect {
		names := tfx.Names()
		if len(names) == 0 {
			return false
		}
		name = names[rand.IntN(len(names))]
	}
	d, ok := tfx.Lookup(name)
	if !ok {
		return false
	}
	effect := d.New()
	term := tfx.NewTerminalFromCells(a.saver.capture, tfx.TerminalConfig{
		Width: a.saver.cols, Height: a.saver.rows, MakeFillCharacters: d.NeedsFillCharacters,
		AnchorText: tfx.AnchorSW, ExistingColorHandling: tfx.DynamicExistingColors,
	})
	engine := tfx.NewEngine(term, tfx.NewRng(rand.Uint64()))
	engine.Clock = tfx.NewVirtualClock(saverFPS)
	if err := effect.Build(engine); err != nil {
		return false
	}
	a.saver.engine, a.saver.effect, a.saver.name = engine, effect, d.Name
	return true
}

func (a *App) saverTakes() bool {
	if !a.saver.active && !a.saver.loading {
		return false
	}
	a.update(func() {
		a.stopScreensaver()
		a.saver.last = time.Now()
		a.invalidate()
	})
	return true
}

func (a *App) stopScreensaver() {
	started, last := a.saver.started, a.saver.last
	a.saver = saverState{started: started, last: last}
}
