package phone

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/ui"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type windowRow = dc.WindowRow

func windowTitle(w dc.WindowRow) string {
	switch {
	case w.DisplayName != "":
		return w.DisplayName
	case w.Title != "":
		return w.Title
	}
	return w.ID
}

func (a *App) pane(r Route) Pane {
	k := r.key()
	if p := a.panes[k]; p != nil {
		return p
	}
	p := a.B.OpenPane(r.Machine, r.Session, r.Window, a.redraw)
	p.Term().SetPalette(TermPalette(a.Style()))
	a.panes[k] = p
	return p
}

func (a *App) closeUnused() {
	keep := map[string]bool{}
	for _, r := range a.stack {
		keep[r.key()] = true
	}
	for _, k := range a.stageKeys {
		keep[k] = true
	}
	if a.find != nil && !keep[a.find.pane] {
		a.find = nil
	}
	for k, p := range a.panes {
		if waiting, late := p.Unsent(); !keep[k] && waiting+late == 0 {
			p.Close()
			delete(a.panes, k)
			if a.fitKey == k {
				a.fitKey = ""
			}
		}
	}
}

func (a *App) agentOf(machine, session, window string) (*dc.Agent, *dc.AttentionItem) {
	for _, m := range a.snap.Machines {
		if m.Name != machine {
			continue
		}
		var ag *dc.Agent
		for i := range m.State.Agents {
			x := m.State.Agents[i]
			if x.Session == session && x.Window == window {
				ag = &x
			}
		}
		for i := range m.State.Items {
			it := m.State.Items[i]
			if it.Session == session && it.Window == window && appui.NeedsItem(&it) {
				return ag, &it
			}
		}
		return ag, nil
	}
	return nil, nil
}

func (s *Style) paneTitle(c *ui.Context, title string, f appui.Font) ui.Element {
	var spans []ui.Span
	start, font := 0, UIFont
	for i, r := range title {
		next := UIFont
		if unicode.Is(unicode.Co, r) {
			next = symbolsFont
		}
		if next != font {
			if i > start {
				spans = append(spans, ui.Span{Text: title[start:i], Font: font})
			}
			start, font = i, next
		}
	}
	if start == 0 && font == UIFont {
		return s.Txt(c, title, f, s.Text)
	}
	spans = append(spans, ui.Span{Text: title[start:], Font: font})
	return ui.RichText(c, spans...).FontSize(f.Size).FixedLineHeight(f.Line).FontWeight(f.Weight).TextColor(s.Text)
}

func (a *App) paneScreen(c *ui.Context, s *Style, r Route, alone bool) {
	p := a.pane(r)
	ag, it := a.agentOf(r.Machine, r.Session, r.Window)
	sub := []string{r.Session, r.Machine}
	harness := r.Harness
	if ag != nil && ag.Harness != "" {
		harness = ag.Harness
	}
	if hn := harnessName(harness); hn != "" {
		sub = append(sub, hn)
	}
	ui.Row(c.Key("pane-header")).Padding(6, 8, 6, 4).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		if alone {
			if s.IconButton(c.Key("back"), "chevron-left", "Back", 48, false).Clicked() {
				a.Back()
			}
		} else {
			ui.Box(c).Width(8)
		}
		s.Tile(c, harness, appui.PhoneTile, nil, s.Ground)
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			s.paneTitle(c, r.Title, fontHeader).SingleLine().Ellipsis("...")
			s.Txt(c, strings.Join(sub, " · "), fontSubhead, s.Text2).SingleLine().Ellipsis("...")
		})
		a.splitButton(c, s, r)
		s.IconButton(c.Key("menu"), "ellipsis", "Pane menu", 48, true).PopoverMenuButton(func(m *ui.Menu) {
			if harness != "" && m.Item("Conversation").Chosen() {
				a.openTalkOf(r, harness)
			}
			if m.Item("Messages").Chosen() {
				a.Open(Route{Kind: routeThread, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: harness}, false)
			}
			if l := a.lastPane; l != nil && l.key() != r.key() {
				if m.Item("Last pane: " + l.Title).Chosen() {
					a.openLastPane(*l)
				}
			}
			if n := a.nextNeed(r); n != nil {
				if m.Item("Next agent that needs you").Chosen() {
					a.openInPlace(Route{Kind: routePane, Machine: n.Machine, Session: n.Session(), Window: n.Window(), Title: n.Name(), Harness: n.Harness()})
				}
			}
			if ag != nil && m.Item("Changes").Chosen() {
				a.Open(Route{Kind: routeReview, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: harness}, false)
			}
			if ag != nil && m.Item("Checkpoints").Chosen() {
				a.Open(Route{Kind: routeCheckpoints, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: harness}, false)
			}
			if a.canPreview() && m.Item("Preview").Chosen() {
				a.Open(Route{Kind: routePreview, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: harness}, false)
			}
			label := "Show the key bar"
			if a.keyBarShown() {
				label = "Hide the key bar"
			}
			if m.Item(label).Chosen() {
				a.runAction(r, actionKeyBar)
			}
			if m.Item("Find in pane").Chosen() {
				a.openFind(r)
			}
			if l := a.link; l.url != "" && l.key == r.key() && p.Term().HasSelection() {
				if m.Item("Open the link").Chosen() {
					c.OpenURL(l.url)
				}
			}
			if m.Item("Copy the selection").Chosen() {
				a.copySelection(p)
			}
			if m.Item("Paste").Chosen() {
				a.pasteInto(c, p)
			}
			a.fitChoice(m, r)
			if m.Item("Larger text").Chosen() {
				a.runAction(r, actionFontBigger)
			}
			if m.Item("Smaller text").Chosen() {
				a.runAction(r, actionFontSmaller)
			}
			if m.Item("Rename the pane").Chosen() {
				a.renamePane(r, r.Title)
			}
			if m.Item("Close the pane").Chosen() {
				a.closePane(r, r.Title)
			}
			if !alone && m.Item("Close").Chosen() {
				a.Back()
			}
		}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
	})
	a.paneSwitcher(c, s, r)
	if e := p.Err(); e != "" {
		s.Txt(c, e, s.Type.Meta, s.Need).PaddingX(20).Wrap()
	}
	a.unsentKeys(c, s, p)
	if a.find != nil && a.find.pane == r.key() {
		a.findBar(c, s, p)
	}
	a.flush = alone
	a.terminal(c.Key("term-"+r.key()), s, r, p, true)
	a.flush = false
	if heldItem(it) && !a.tabletopOn() {
		row := Row{Machine: r.Machine, Agent: ag, Item: it, Since: it.Since}
		if ag != nil {
			row.State = ag.State
		}
		a.floatingCard(c, s, row, false)
	}
	if a.keyBarShown() && !a.tabletopOn() {
		a.keyBar(c, s, p, r)
	}
}

func (a *App) openTalkOf(r Route, harness string) {
	if n := len(a.stack); n > 1 && a.stack[n-1].Kind == routePane && a.stack[n-2].Kind == routeTalk && a.stack[n-2].key() == r.key() {
		a.Back()
		return
	}
	a.Open(Route{Kind: routeTalk, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: harness}, false)
}

func (a *App) floatingCard(c *ui.Context, s *Style, r Row, narrow bool) {
	v := a.askOf(r)
	if !appui.Answerable(r.Item) {
		a.readAsk(c, r, v)
	}
	title, cmd := askTitle(r, v), ""
	if appui.Answerable(r.Item) {
		title, cmd = Decision(r.Item)
	}
	if (a.lay.Regions > 1 || a.lay.Short) && !narrow {
		a.floatingBar(c, s, r)
		return
	}
	armed, swapped := a.surface(c, "float-"+talkRoute(r).key(), askSig(r))
	card := s.card(c.Key("float")).Margin(0, 12, 12, 12).Padding(18, 20).Gap(10).Radius(appui.FloatRadius).Shrink(0)
	card.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(10, 10).Radius(5).Background(s.Need)
			s.Txt(c, title, appui.Font{Size: 20, Line: 26, Weight: 600}, s.Text).Grow(1).Basis(0).SingleLine().Ellipsis("...")
			s.Txt(c, Age(a.now(), r.Since, false), s.Type.Meta, s.Text3)
		})
		if cmd != "" {
			s.Mono(c, cmd, appui.Font{Size: 14, Line: 20, Weight: 400}, s.Text2).Wrap().MaxLines(cardLines)
		}
		a.askState(c, s, r, v, swapped)
		a.quickAnswers(c, s, r, v, armed, true)
	})
	if card.Clicked() {
		a.review(r)
	}
}

type paneState struct {
	drawn                uint64
	flush                bool
	keyText              string
	hwKeys               bool
	panX                 float32
	cursorX, cursorY     int
	following, overflowX bool
	visibleCols          float32
	scroll               paneScroll
	fingers              map[uint64][2]float32
	starts               map[uint64][2]float32
	pinchFrom            float32
	gestured, tapped     bool
	cellW                float32
	cellH                float32
	cols, rows           int
	shownFrom, shownTo   int
	offX, offY           float32
	caret                ui.Rect
	pressCell            [2]int
	pressOnly            bool
	fitCols, fitRows     int
}

func (a *App) terminal(c *ui.Context, s *Style, r Route, p Pane, chosen bool) bool {
	layer := ui.Box(c).Grow(1).Basis(0).Margin(0, 8).ClipX().ClipY()
	var clicked bool
	layer.Children(func() {
		clicked = a.terminalInput(c, s, layer, r, p, chosen)
	})
	return clicked
}

func (a *App) terminalInput(c *ui.Context, s *Style, layer ui.Element, r Route, p Pane, chosen bool) bool {
	t := p.Term()
	box := ui.Box(c.Key("terminal")).Grow(1).Basis(0).Focusable().FocusRing(false).ClipX().ClipY()
	ps := ui.Local(box, "pane", func() paneState { return paneState{fingers: map[uint64][2]float32{}, starts: map[uint64][2]float32{}} })
	frame := t.Frame()
	box.Label(frameText(frame, ps.shownFrom, ps.shownTo))
	a.selectionTools(c, s, layer, p, ps, frame)
	ps.flush = a.flush
	least := minFitCols
	if a.lay.Width == appui.Expanded {
		least = wideMinCols
	}
	key := r.key()
	box.Draw(func(pt *ui.Painter, rect ui.Rect) {
		a.drawTerm(pt, rect, s, t, ps)
		if a.fitKey == key {
			fitPane(p, ps, least)
		} else {
			p.Fit(0, 0)
		}
	})
	if a.typing == key {
		takeText(box).TextCaret(ps.caret)
	}
	box.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
			a.termInput(r, p, ps, ev)
		}
	})
	box.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp, ui.InputScroll:
			a.termInput(r, p, ps, ev)
		}
		return ev.Kind == ui.InputScroll
	})
	a.litPanes[key] = true
	clicked := box.Clicked()
	if _, _, dragged := box.DragEnded(); clicked && chosen && ps.tapped && !dragged && !ps.gestured {
		a.openKeyboard(c, key)
	}
	ps.tapped = false
	focus := a.focusTerm == key || a.lastTerm == key && ps.drawn != a.frame-1
	ps.drawn, a.termDrawn = a.frame, true
	if focus {
		a.focusTerm = ""
		box.Focus()
	}
	if focus || box.Focused() {
		a.termFocus = key
	} else if a.lastTerm == key {
		a.lastTerm = ""
	}
	a.termGestures(c, box, r, p, ps)
	box.ContextMenu(func(m *ui.Menu) {
		a.fitChoice(m, r)
		if m.Item("Copy").Chosen() {
			a.copySelection(p)
		}
		if m.Item("Paste").Chosen() {
			a.pasteInto(c, p)
		}
		if m.Item("Find in pane").Chosen() {
			a.openFind(r)
		}
		if ag, _ := a.agentOf(r.Machine, r.Session, r.Window); ag != nil && ag.Harness != "" && m.Item("Conversation").Chosen() {
			a.openTalkOf(r, ag.Harness)
		}
		if m.Item("Messages").Chosen() {
			a.Open(Route{Kind: routeThread, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness}, false)
		}
	})
	return clicked
}

func (a *App) openKeyboard(c *ui.Context, pane string) {
	a.focusTerm = pane
	if a.kbShown {
		a.typing = pane
		return
	}
	a.typing, a.typeNext, a.typeAt = "", pane, a.frame+1
	c.Invalidate()
}

func (a *App) fitChoice(m *ui.Menu, r Route) {
	label := "Resize pane to fit this device"
	if a.fitKey == r.key() {
		label = "Stop resizing the pane"
	}
	if m.Item(label).Chosen() {
		if a.fitKey == r.key() {
			a.fitKey = ""
		} else {
			a.fitKey = r.key()
		}
		a.redraw()
	}
}

func (ps *paneState) followCursor(f termview.Frame, avail float32) {
	limit := max(0, float32(f.Cols)*ps.cellW-avail)
	ps.overflowX = limit > 0
	if cur := f.Cursor; cur != nil {
		if !ps.following || ps.visibleCols != avail/ps.cellW || ps.cursorX != cur.X || ps.cursorY != cur.Y {
			left := float32(cur.X) * ps.cellW
			ps.panX = max(left+ps.cellW-avail, min(ps.panX, left))
		}
		ps.cursorX, ps.cursorY = cur.X, cur.Y
	}
	ps.visibleCols = avail / ps.cellW
	ps.following = f.Cursor != nil
	ps.panX = min(max(ps.panX, 0), limit)
}

func (a *App) drawTerm(pt *ui.Painter, rect ui.Rect, s *Style, t *termview.Term, ps *paneState) {
	f := t.Frame()
	bg := s.Pane
	if ps.flush {
		bg = s.Ground
	}
	pt.Fill(rect, bg, 12)
	if f.Cols <= 0 || f.Rows <= 0 {
		return
	}
	const probe = "MMMMMMMMMM"
	w10, lh10 := pt.MeasureText(0, ui.Span{Text: probe, Font: MonoFont, Size: 10})
	if w10 <= 0 || lh10 <= 0 {
		return
	}
	size := float32(13) * a.fontScale
	pad := float32(10)
	avail := rect.W - 2*pad
	ps.fitCols = int(avail / (w10 / 100 * size))
	ps.fitRows = int((rect.H - 2*pad) / (18.0 / 13.0 * size))
	cellW := w10 / 100 * size
	if w, _ := pt.MeasureText(0, ui.Span{Text: probe, Font: MonoFont, Size: size}); w > 0 {
		cellW = w / float32(len(probe))
	}
	cellH := 18.0 / 13.0 * size
	_, lineH := pt.MeasureText(0, ui.Span{Text: probe, Font: MonoFont, Size: size})
	th := pt.Theme()
	strut, mono := ui.Font{Family: th.Font, Size: th.FontSize}.Metrics(), ui.Font{Family: MonoFont, Size: size}.Metrics()
	baseline := lineH - max(strut.Descent+strut.LineGap/2, mono.Descent+mono.LineGap/2)
	textY := cellH/2 + (mono.Ascent-mono.Descent)/2 - baseline
	ps.cellW, ps.cellH, ps.cols, ps.rows = cellW, cellH, f.Cols, f.Rows
	ps.followCursor(f, avail)
	x := rect.X + pad - ps.panX
	used := usedRows(f)
	usedH := cellH * float32(used)
	overflow := usedH > rect.H-2*pad
	back := t.Offset() > 0
	fit := int((rect.H - 2*pad) / cellH)
	y := rect.Y + pad
	ps.shownFrom, ps.shownTo = 0, 0
	if overflow {
		ps.shownTo = fit
		if !back {
			end := used
			if f.Cursor != nil {
				end = min(end, max(fit, f.Cursor.Y+max(1, fit/2)))
			}
			y = rect.Y + rect.H - pad - float32(end)*cellH
			ps.shownFrom, ps.shownTo = end-fit, end
		}
	}
	ps.offX, ps.offY = x-rect.X, y-rect.Y
	ps.caret = ui.Rect{X: ps.offX, Y: ps.offY, W: 1, H: cellH}
	if cur := f.Cursor; cur != nil {
		ps.caret.X += float32(cur.X) * cellW
		ps.caret.Y += float32(cur.Y) * cellH
	}
	pt.Clip(rect, 12, func() {
		drawFrame(pt, x, y, f, size, cellW, cellH, textY, s)
		if overflow {
			edge, angle := rect, float32(180)
			edge.H = 40
			if back || ps.shownFrom == 0 {
				edge.Y, angle = rect.Y+rect.H-edge.H, 0
			}
			pt.FillGradient(edge, ui.LinearGradient{Stops: []ui.GradientStop{{At: 0, Color: bg}, {At: 1, Color: ui.Color{R: bg.R, G: bg.G, B: bg.B, A: 0}}}, Angle: angle}, 0)
		}
	})
}

func frameText(f termview.Frame, from, to int) string {
	var b strings.Builder
	var row strings.Builder
	lines := f.Lines
	if to > 0 && to <= len(lines) && from >= 0 && from < to {
		lines = lines[from:to]
	}
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		row.Reset()
		for _, run := range line.Runs {
			row.WriteString(run.Text)
		}
		b.WriteString(strings.TrimRight(row.String(), " "))
	}
	return strings.TrimRight(b.String(), "\n")
}

func usedRows(f termview.Frame) int {
	n := 0
	if f.Cursor != nil {
		n = f.Cursor.Y + 1
	}
	for i := len(f.Lines) - 1; i >= n; i-- {
		for _, run := range f.Lines[i].Runs {
			if run.Bg != nil || strings.TrimSpace(run.Text) != "" {
				return i + 1
			}
		}
	}
	return n
}

const minFitCols, minFitRows = 20, 6

const wideMinCols = 40

func fitPane(p Pane, ps *paneState, least int) {
	if ps.fitCols >= least && ps.fitRows >= minFitRows {
		p.Fit(ps.fitCols, ps.fitRows)
		return
	}
	p.Fit(0, 0)
}

func drawFrame(pt *ui.Painter, x, y float32, f termview.Frame, size, cellW, cellH, textY float32, s *Style) {
	scale := pt.Scale()
	if scale <= 0 {
		scale = 1
	}
	snap := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
	colX := func(c int) float32 { return snap(x + float32(c)*cellW) }
	for row, line := range f.Lines {
		ly := y + float32(row)*cellH
		y0, y1 := snap(ly), snap(ly+cellH)
		for _, run := range line.Runs {
			x0, x1 := colX(run.Col), colX(run.Col+run.Cells)
			cell := ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
			if run.Bg != nil {
				pt.Fill(cell, col(run.Bg), 0)
			}
			r, n := utf8.DecodeRuneInString(run.Text)
			if n == len(run.Text) && drawn(r) {
				drawBox(pt, r, cell, col(run.Fg))
				continue
			}
			if strings.TrimLeft(run.Text, " ") == "" {
				continue
			}
			sp := ui.Span{Text: run.Text, Font: MonoFont, Size: size, Color: col(run.Fg), Italic: run.Italic}
			if run.Bold {
				sp.Weight = 700
			}
			if unicode.Is(unicode.Co, r) {
				drawSymbol(pt, cell, sp)
				continue
			}
			pt.RichText(x0, ly+textY, 0, sp)
		}
		if line.SelTo > line.SelFrom {
			pt.Fill(ui.Rect{X: x + float32(line.SelFrom)*cellW, Y: ly, W: float32(line.SelTo-line.SelFrom) * cellW, H: cellH}, ui.Color{R: s.Accent.R, G: s.Accent.G, B: s.Accent.B, A: 80}, 2)
		}
	}
	if cur := f.Cursor; cur != nil {
		pt.Fill(ui.Rect{X: x + float32(cur.X)*cellW, Y: y + float32(cur.Y)*cellH, W: max(cellW, 2), H: cellH}, ui.RGBA(0x80, 0x80, 0x88, 0.45), 1)
	}
}

func (ps *paneState) cellAt(x, y float32) (int, int) {
	if ps.cellW <= 0 || ps.cellH <= 0 {
		return 0, 0
	}
	cx := int((x - ps.offX) / ps.cellW)
	cy := int((y - ps.offY) / ps.cellH)
	return min(max(cx, 0), ps.cols-1), min(max(cy, 0), ps.rows-1)
}

func (a *App) termGestures(c *ui.Context, box ui.Element, r Route, p Pane, ps *paneState) {
	t := p.Term()
	touches := box.Touches()
	for _, tc := range touches {
		switch tc.Phase {
		case ui.TouchBegan:
			ps.starts[tc.ID] = [2]float32{tc.X, tc.Y}
			ps.fingers[tc.ID] = [2]float32{tc.X, tc.Y}
			if len(ps.fingers) == 1 {
				ps.gestured = false
			}
			if len(ps.fingers) == 2 {
				ps.pinchFrom = spread(ps.fingers)
			}
		case ui.TouchMoved:
			ps.fingers[tc.ID] = [2]float32{tc.X, tc.Y}
			if len(ps.fingers) == 2 && ps.pinchFrom > 0 && !ps.gestured {
				d := spread(ps.fingers)
				switch {
				case d > ps.pinchFrom*1.25:
					a.paneGesture(r, appui.GesturePinchOut)
					ps.pinchFrom = d
				case d < ps.pinchFrom*0.8:
					a.paneGesture(r, appui.GesturePinchIn)
					ps.pinchFrom = d
				}
			}
		case ui.TouchEnded, ui.TouchCanceled:
			if len(ps.fingers) == 2 && !ps.gestured && tc.Phase == ui.TouchEnded {
				st := ps.starts[tc.ID]
				dx, dy := tc.X-st[0], tc.Y-st[1]
				if abs(dx) > 90 && abs(dy) < abs(dx)/2 {
					ps.gestured = true
					if dx < 0 {
						a.paneGesture(r, appui.GestureSwipe2Left)
					} else {
						a.paneGesture(r, appui.GestureSwipe2Right)
					}
				}
			}
			if len(ps.fingers) == 1 && !ps.gestured && tc.Phase == ui.TouchEnded {
				st := ps.starts[tc.ID]
				dx, dy := tc.X-st[0], tc.Y-st[1]
				switch {
				case st[1] < 28 && dy > 120 && abs(dx) < dy/2:
					a.paneGesture(r, appui.GestureEdgeDown)
				case abs(dx) > 110 && abs(dy) < abs(dx)/2 && !ps.overflowX && !t.HasSelection():
					if dx < 0 {
						a.paneGesture(r, appui.GestureSwipeLeft)
					} else {
						a.paneGesture(r, appui.GestureSwipeRight)
					}
				}
			}
			delete(ps.fingers, tc.ID)
			delete(ps.starts, tc.ID)
		}
	}
	if box.LongPressed() {
		if x, y, ok := box.PointerPosition(); ok {
			cx, cy := ps.cellAt(x, y)
			at := t.PointAt(cx, cy)
			t.SelectWord(at)
			a.link = paneLink{key: r.key(), url: t.LinkAt(at)}
			ps.gestured = true
		}
	}
	canceled := box.PressCanceled() || len(touches) == 1 && touches[0].Phase == ui.TouchCanceled
	if len(touches) > 1 || canceled || ps.gestured || t.HasSelection() {
		ps.scroll = paneScroll{}
	}
	if dx, dy, ok := box.Dragged(); ok && len(touches) <= 1 {
		x, y, over := box.PointerPosition()
		if t.HasSelection() && ps.gestured && over {
			cx, cy := ps.cellAt(x, y)
			t.Extend(t.PointAt(cx, cy))
		} else if abs(dy) > abs(dx) && ps.cellH > 0 && ps.scroll.active {
			ps.scroll.x, ps.scroll.y = ps.cellAt(x, y)
			ps.scroll.move(p, dy/ps.cellH)
		} else if abs(dx) > abs(dy) {
			ps.panX -= dx
		}
	}
	if vx, vy, ended := box.DragEnded(); ended && ps.scroll.active {
		if abs(vy) <= abs(vx) || ps.cellH <= 0 {
			ps.scroll = paneScroll{}
			return
		}
		limit := float32(90)
		if ps.scroll.mode.Mouse || ps.scroll.mode.Alternate {
			limit = 24
		}
		ps.scroll.velocity = min(limit, max(-limit, vy/ps.cellH))
		ps.scroll.last = c.Now()
		ps.scroll.rest = 0
	}
	ps.scroll.coast(c, p)
}

type paneScroll struct {
	active         bool
	mode           termview.WheelMode
	x, y           int
	rest, velocity float32
	last           time.Time
}

func (s *paneScroll) move(p Pane, rows float32) {
	s.rest += rows
	n := int(s.rest)
	s.rest -= float32(n)
	b, ok := p.Term().Swipe(n, s.x, s.y, s.mode)
	if !ok {
		*s = paneScroll{}
		return
	}
	if len(b) > 0 {
		p.Send(b)
	}
}

func (s *paneScroll) coast(c *ui.Context, p Pane) {
	if !s.active || s.last.IsZero() {
		return
	}
	dt := c.Now().Sub(s.last).Seconds()
	if dt > 0.1 || abs(s.velocity) < 3 {
		*s = paneScroll{}
		return
	}
	if dt > 0 {
		decay := float32(math.Exp(-7 * dt))
		rows := s.velocity * (1 - decay) / 7
		s.velocity *= decay
		s.last = c.Now()
		s.move(p, rows)
	}
	c.After(time.Second / 60)
}

func spread(f map[uint64][2]float32) float32 {
	var pts [][2]float32
	for _, p := range f {
		pts = append(pts, p)
	}
	if len(pts) < 2 {
		return 0
	}
	dx, dy := pts[0][0]-pts[1][0], pts[0][1]-pts[1][1]
	return float32(sqrt(float64(dx*dx + dy*dy)))
}

func sqrt(v float64) float64 {
	if v <= 0 {
		return 0
	}
	z := v
	for range 20 {
		z = (z + v/z) / 2
	}
	return z
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (a *App) termInput(r Route, p Pane, ps *paneState, ev ui.InputEvent) {
	t := p.Term()
	switch ev.Kind {
	case ui.InputText:
		ps.scroll = paneScroll{}
		if ev.Text == ps.keyText && ps.keyText != "" {
			ps.keyText = ""
			return
		}
		ps.keyText = ""
		if ev.Text != "" && ev.Mods&(ui.Ctrl|ui.Super) == 0 {
			t.ScrollToBottom()
			p.Send(t.Text(ev.Text))
		}
	case ui.InputKeyDown:
		ps.scroll = paneScroll{}
		if ev.Mods&ui.Super != 0 || a.chordAction(ev) != "" {
			return
		}
		if k, ok := keyEvent(ev); ok {
			t.ScrollToBottom()
			p.Send(t.Key(k))
			return
		}
		if txt := keyText(ev); txt != "" {
			ps.keyText = txt
			p.Send(t.Text(txt))
		}
	case ui.InputScroll:
		ps.scroll = paneScroll{}
		cx, cy := ps.cellAt(ev.X, ev.Y)
		lines := int(-ev.DY / 18)
		if lines == 0 && ev.DY != 0 {
			lines = 1
			if ev.DY > 0 {
				lines = -1
			}
		}
		if b := t.Wheel(lines, cx, cy); len(b) > 0 {
			p.Send(b)
		}
		a.redraw()
	case ui.InputPointerDown:
		ps.scroll = paneScroll{active: isTouch(ev), mode: t.WheelMode()}
		ps.gestured = false
		if ev.Button == 0 && !isTouch(ev) {
			cx, cy := ps.cellAt(ev.X, ev.Y)
			if t.WantsMouse() {
				p.Send(t.Mouse(vt.MouseClick{X: cx, Y: cy, Button: vt.MouseLeft}))
				return
			}
			if ev.Clicks >= 2 {
				t.SelectWord(t.PointAt(cx, cy))
			} else {
				t.Select(t.PointAt(cx, cy))
				ps.pressCell, ps.pressOnly = [2]int{cx, cy}, true
			}
		}
	case ui.InputPointerMove:
		if ev.Button == 0 && !isTouch(ev) && t.HasSelection() {
			cx, cy := ps.cellAt(ev.X, ev.Y)
			if ps.pressCell == [2]int{cx, cy} {
				return
			}
			ps.pressOnly = false
			t.Extend(t.PointAt(cx, cy))
			a.redraw()
		}
	case ui.InputPointerUp:
		ps.tapped = ev.Button == 0 && !ev.Canceled
		if ev.Canceled {
			ps.scroll = paneScroll{}
		}
		if ps.pressOnly {
			ps.pressOnly = false
			t.ClearSelection()
		}
		if !isTouch(ev) && t.WantsMouse() {
			cx, cy := ps.cellAt(ev.X, ev.Y)
			p.Send(t.Mouse(vt.MouseRelease{X: cx, Y: cy, Button: vt.MouseLeft}))
		}
	}
}

func isTouch(ev ui.InputEvent) bool { return ev.Pointer == ui.PointerTouch }

func keyText(ev ui.InputEvent) string {
	if ev.Mods&(ui.Ctrl|ui.Alt|ui.Super) != 0 {
		return ""
	}
	switch {
	case ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ:
		r := rune('a' + int(ev.Key-ui.KeyA))
		if ev.Mods&ui.Shift != 0 {
			r -= 'a' - 'A'
		}
		return string(r)
	case ev.Key >= ui.Key0 && ev.Key <= ui.Key9 && ev.Mods&ui.Shift == 0:
		return string(rune('0' + int(ev.Key-ui.Key0)))
	case ev.Key == ui.KeySpace:
		return " "
	}
	return ""
}

var uiKeys = map[ui.Key]rune{
	ui.KeyEnter: vt.KeyEnter, ui.KeyBackspace: vt.KeyBackspace, ui.KeyTab: vt.KeyTab, ui.KeyEscape: vt.KeyEscape,
	ui.KeyUp: vt.KeyUp, ui.KeyDown: vt.KeyDown, ui.KeyRight: vt.KeyRight, ui.KeyLeft: vt.KeyLeft,
	ui.KeyHome: vt.KeyHome, ui.KeyEnd: vt.KeyEnd, ui.KeyPageUp: vt.KeyPgUp, ui.KeyPageDown: vt.KeyPgDown,
	ui.KeyDelete: vt.KeyDelete,
}

func keyEvent(ev ui.InputEvent) (vt.KeyPressEvent, bool) {
	var mod termview.Mods
	if ev.Mods&ui.Ctrl != 0 {
		mod |= termview.ModCtrl
	}
	if ev.Mods&ui.Alt != 0 {
		mod |= termview.ModAlt
	}
	if ev.Mods&ui.Shift != 0 {
		mod |= termview.ModShift
	}
	if code, ok := uiKeys[ev.Key]; ok {
		return vt.KeyPressEvent{Code: code, Mod: mod}, true
	}
	if ev.Mods&(ui.Ctrl|ui.Alt) != 0 && len(chordKeys[ev.Key]) == 1 {
		return vt.KeyPressEvent{Code: rune(chordKeys[ev.Key][0]), Mod: mod}, true
	}
	return vt.KeyPressEvent{}, false
}

var barIcons = map[string]string{
	"send:up": "arrow-up", "send:down": "arrow-down", "send:left": "arrow-left", "send:right": "arrow-right",
	"gui_inbox": "inbox",
}

func (a *App) keyBar(c *ui.Context, s *Style, p Pane, r Route) {
	t := p.Term()
	row := ui.Column(c.Key("keybar")).Height(appui.KeyBarHeight).Shrink(0).Justify(ui.Center)
	width := row.LayoutBounds().W
	if width == 0 {
		c.Invalidate()
	}
	compact := width < float32(len(a.bar)+1)*56
	gap, pad := float32(6), float32(8)
	if compact {
		gap, pad = 3, 4
	}
	const keyHeight = 44
	keys := a.bar
	if compact {
		keys = keys[:min(8, len(keys))]
	}
	stacked := compact && width < 10*keyHeight+9*gap+2*pad
	if stacked {
		row.Height(appui.KeyBarHeight + keyHeight + gap).Gap(gap)
	}
	press := func(k termview.BarKey) {
		send, action := t.Press(k)
		if len(send) > 0 {
			t.ScrollToBottom()
			p.Send(send)
		}
		a.runAction(r, action)
		a.focusTerm = r.key()
	}
	draw := func(start, end int, more, keyboard bool) {
		ui.Row(c).Height(keyHeight).PaddingX(pad).Gap(gap).Children(func() {
			for i := start; i < end; i++ {
				k := keys[i]
				latched := k.Kind == termview.LatchMod && t.Latched()&k.Mod != 0
				bg, fg := s.Fill, s.Text
				if latched {
					bg, fg = s.PrimBg, s.PrimFg
				}
				b := ui.ButtonBase(c.Key(i)).Height(keyHeight).Grow(1).Basis(0).Radius(appui.KeyRadius).Center().Background(bg).Label(barLabel(k))
				if !compact && len(barLabel(k)) >= 4 && barIcons[k.Entry] == "" {
					b.Grow(1.35)
				}
				b.Children(func() {
					if ic, ok := barIcons[k.Entry]; ok {
						Icon(c, ic, 18, fg)
						return
					}
					font := fontKey
					if compact {
						font.Size = 14
						if width < 360 {
							font.Size = 12
						}
					}
					if latched {
						font.Weight = 700
					}
					s.Txt(c, barLabel(k), font, fg).SingleLine()
				})
				if b.Clicked() {
					press(k)
				}
			}
			button := func(id, icon, label string) ui.Element {
				return ui.ButtonBase(c.Key(id)).Grow(1).Basis(0).Height(keyHeight).Radius(appui.KeyRadius).Background(s.Fill2).Center().Label(label).Children(func() { Icon(c, icon, 19, s.Text) })
			}
			if more && len(keys) < len(a.bar) {
				button("more", "ellipsis", "More keys").PopoverMenuButton(func(m *ui.Menu) {
					for _, k := range a.bar[len(keys):] {
						if m.Item(barLabel(k)).Chosen() {
							press(k)
						}
					}
				}, ui.PopoverMenuButtonOptions{At: ui.AnchorTopEnd, Self: ui.AnchorBottomEnd})
			}
			if keyboard && button("kbd", "keyboard", "Keyboard").Clicked() {
				a.openKeyboard(c, r.key())
			}
		})
	}
	row.Children(func() {
		if stacked {
			split := len(keys) / 2
			draw(0, split, true, false)
			draw(split, len(keys), false, true)
		} else {
			draw(0, len(keys), true, true)
		}
	})
}

func barLabel(k termview.BarKey) string {
	switch k.Entry {
	case "gui_inbox":
		return "Inbox"
	case "send:ctrl+c":
		return "^C"
	}
	return k.Label
}

func (a *App) paneReply(c *ui.Context, s *Style, r Route) {
	ag, _ := a.agentOf(r.Machine, r.Session, r.Window)
	if ag == nil {
		return
	}
	a.composer(c, s, r, ag, nil, func() {})
}

func (a *App) unsentKeys(c *ui.Context, s *Style, p Pane) {
	waiting, late := p.Unsent()
	if waiting == 0 && late == 0 {
		return
	}
	words := "Your typing waits until the pane connects."
	if late > 0 {
		words = "Some of your typing did not reach the pane."
	}
	ui.Column(c.Key("unsent-keys")).Margin(4, 12, 8, 12).Padding(12, 16).Gap(10).Radius(appui.PhoneSelRadius).Background(s.Well).Shrink(0).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Shrink(0)
			s.Txt(c, words, s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
		})
		if late == 0 {
			return
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if s.Pill(c.Key("drop"), "Discard", btnGhost, 48).Clicked() {
				p.DropUnsent()
			}
			if s.Pill(c.Key("send"), "Send now", btnSecondary, 48).Disabled(p.Err() != "").DimDisabled(true).Clicked() {
				p.SendUnsent()
			}
		})
	})
}

func (a *App) floatingBar(c *ui.Context, s *Style, r Row) {
	v := a.askOf(r)
	title, cmd := askTitle(r, v), ""
	if appui.Answerable(r.Item) {
		title, cmd = Decision(r.Item)
	}
	armed, swapped := a.surface(c, "float-"+talkRoute(r).key(), askSig(r))
	card := s.card(c.Key("floatbar")).Row().Margin(0, 12, 12, 12).Padding(14, 14, 14, 20).Gap(16).AlignItems(ui.Center).Radius(appui.FloatRadius).Shrink(0)
	card.Children(func() {
		ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(s.Need)
				s.Txt(c, title, appui.Font{Size: 17, Line: 22, Weight: 600}, s.Text).SingleLine().Ellipsis("...").Shrink(1)
			})
			if cmd != "" {
				s.Mono(c, cmd, appui.Font{Size: 13, Line: 18, Weight: 400}, s.Text2).Wrap().MaxLines(cardLines)
			}
			a.askState(c, s, r, v, swapped)
		})
		a.quickAnswers(c, s, r, v, armed, false)
	})
	if card.Clicked() {
		a.review(r)
	}
}

func (a *App) openLastPane(l Route) {
	if n := len(a.stack); n > 0 && a.stack[n-1].Kind == routePane && a.lay.Regions <= 1 {
		a.stack = a.stack[:n-1]
	}
	a.Open(l, a.lay.Regions > 1)
}
