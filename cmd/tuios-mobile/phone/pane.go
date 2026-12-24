//go:build mygo0

package phone

import (
	"cmp"
	"math"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type windowRow = dc.WindowRow

func (a *App) pane(r Route) Pane {
	k := r.key()
	s := a.Style()
	if p := a.panes[k]; p != nil {
		if dark, ok := a.paneDark[k]; ok && dark != s.Dark {
			a.paneDark[k] = s.Dark
			p.Term().SetPalette(TermPalette(s))
		}
		return p
	}
	p := a.B.OpenPane(r.Machine, r.Session, r.Window, a.redraw)
	p.Term().SetPalette(TermPalette(s))
	if a.paneDark == nil {
		a.paneDark = map[string]bool{}
	}
	a.panes[k], a.paneDark[k] = p, s.Dark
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
	if a.move != nil {
		keep[a.move.to.key()] = true
	}
	if a.find != nil && !keep[a.find.pane] {
		a.find = nil
	}
	for k, p := range a.panes {
		if waiting, late := p.Unsent(); !keep[k] && waiting+late == 0 {
			p.Close()
			delete(a.panes, k)
			delete(a.fitPane, k)
			delete(a.paneDark, k)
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
	header := func() {
		if alone {
			if s.IconButton(c.Key("back"), "chevron-left", "Back", 48, false).Clicked() {
				a.leavePage()
			}
		} else {
			ui.Box(c).Width(8)
		}
		s.Tile(c, harness, appui.PhoneTile, nil, s.Ground)
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			title := r.Title
			if t := a.titles[r.key()]; t != "" && (ag == nil || ag.Name == "") {
				title = t
			}
			s.paneTitle(c, title, fontHeader).SingleLine().Ellipsis("...")
			if !a.offlineLine(c, s, p) {
				s.Txt(c, strings.Join(sub, " · "), fontSubhead, s.Text2).SingleLine().Ellipsis("...")
			}
		})
		a.splitButton(c, s, r, 48)
		a.menuButton(c, s, "pane-menu", s.iconLook(c, "ellipsis", "Pane menu"), func() menuSpec { return a.paneMenu(c, r, p, ag, harness, alone) })
	}
	if a.tightTyping() {
		a.tightOffline(c, s, p)
	} else {
		ui.Row(c.Key("pane-header")).Padding(6, 8, 6, 4).Gap(6).AlignItems(ui.Center).Shrink(0).Children(header)
		a.paneSwitcher(c, s, r)
	}
	if e := p.Err(); e != "" && e != Offline && !a.moving(r.key()) {
		s.Txt(c, e, s.Type.Meta, s.Need).PaddingX(20).Wrap()
	}
	a.typingRefused(c, s, r, p)
	a.unsentKeys(c, s, p)
	if a.find != nil && a.find.pane == r.key() {
		a.findBar(c, s, p)
	}
	a.flush = alone
	a.terminal(c.Key("term-"+r.key()), s, r, p, true)
	a.flush = false
	if row := (Row{Machine: r.Machine, Agent: ag, Item: it, State: stateOf(ag)}); heldItem(it) && !a.tabletopOn() && !a.barAnswers(row) {
		row.Since = it.Since
		a.floatingCard(c, s, row, false)
	}
	if a.barFor(r) && !a.tabletopOn() {
		a.keyBar(c, s, p, r, nil)
	}
}

func (a *App) openTalkOf(r Route, harness string) {
	if n := len(a.stack); n > 1 && a.stack[n-1].Kind == routePane && a.stack[n-2].Kind == routeTalk && a.stack[n-2].key() == r.key() {
		a.leavePage()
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
	flush, grow, look    bool
	keyText              string
	hwKeys               bool
	panX                 float32
	cursorX, cursorY     int
	following, overflowX bool
	visibleCols          float32
	hand                 hand
	view                 viewport
	scroll               paneScroll
	step                 wheelStep
	turn                 float32
	ends                 int
	tapped, tapTouch     bool
	tapCell              [2]int
	cellW                float32
	cellH                float32
	cols, rows           int
	shownFrom, shownTo   int
	offX, offY           float32
	caret                ui.Rect
	lift                 float32
	pressCell            [2]int
	pressOnly            bool
	fitCols, fitRows     int
	paste                *ui.Point
}

func (a *App) terminal(c *ui.Context, s *Style, r Route, p Pane, chosen bool) bool {
	layer := ui.Box(c).Grow(1).Basis(0).ClipX().ClipY()
	layer.Margin(0, 8, a.liftTerm(c, r.key(), layer), 8)
	var clicked bool
	layer.Children(func() {
		clicked = a.terminalInput(c, s, layer, r, p, chosen)
		a.drawFade(c, s, r.key())
	})
	return clicked
}

func (a *App) terminalInput(c *ui.Context, s *Style, layer ui.Element, r Route, p Pane, chosen bool) bool {
	t := p.Term()
	box := ui.Box(c.Key("terminal")).Grow(1).Basis(0).Focusable().FocusRing(false).ClipX().ClipY()
	ps := ui.Local(box, "pane", func() paneState { return paneState{} })
	ps.live(t)
	frame := t.Frame()
	box.Label(frameText(frame, ps.shownFrom, ps.shownTo))
	a.selectionTools(c, s, layer, p, ps, frame)
	a.pasteHere(c, s, layer, p, ps)
	a.toEnd(c, s, layer, p, ps, frame)
	ps.flush, ps.grow, ps.look = a.flush, a.growable(c, r), a.viewOnly(r.Machine)
	a.lookPanes[r.key()] = ps.look
	if !ps.grow {
		a.grown = 1
	}
	key := r.key()
	ps.lift = a.tray.liftOf(key)
	a.tray.coverOf(key, box.Bounds(), ps.caret)
	box.Draw(func(pt *ui.Painter, rect ui.Rect) {
		a.drawTerm(pt, rect, s, t, ps)
		if a.easing {
			return
		}
		if a.fits(key) && !ps.look {
			fitTo(p, ps)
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
			if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputScroll {
				p.Used()
			}
			a.termInput(r, p, ps, ev)
		}
		return ev.Kind == ui.InputScroll
	})
	a.litPanes[key], a.inView[key] = true, true
	a.termGestures(c, box, r, p, ps)
	clicked := box.Clicked()
	_, _, dragged := box.DragEnded()
	switch {
	case !clicked || !chosen || !ps.tapped:
	case ps.tapTouch && !ps.hand.did:
		a.fingerTap(c, p, ps, key)
	case !ps.tapTouch && !dragged:
		a.openKeyboard(c, key)
	}
	ps.tapped = false
	focus := a.focusTerm == key || a.focusTerm == "" && a.lastTerm == key && ps.drawn != a.frame-1
	if (ps.drawn == 0 || ps.drawn != a.frame-1) && a.inUse() {
		p.Used()
	}
	ps.drawn, a.termDrawn = a.frame, true
	if focus {
		a.focusTerm = ""
		box.Focus()
	}
	if focus || box.Focused() && a.termFocus == "" {
		a.termFocus = key
		a.shown = shownTerm{key, *ps}
	} else if a.lastTerm == key && !a.covers() && !a.covered {
		a.lastTerm = ""
	}
	a.contextMenu(c, s, "terminal-"+key, box, func() menuSpec { return a.terminalMenu(c, r, p) })
	return clicked
}

func (a *App) openKeyboard(c *ui.Context, pane string) {
	a.focusTerm = pane
	if a.lookPanes[pane] {
		return
	}
	if a.kbShown {
		a.typing = pane
		return
	}
	a.typing, a.typeNext, a.typeAt = "", pane, a.frame+1
	c.Invalidate()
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

const (
	maxGrow = 1.45
	minLook = 0.35
)

func (a *App) growable(c *ui.Context, r Route) bool {
	top := a.top()
	return a.wide(c) && (!a.fits(r.key()) || a.viewOnly(r.Machine)) && top != nil && top.Kind == routePane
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
	ps.fitRows = int((rect.H + ps.lift - 2*pad) / (18.0 / 13.0 * size))
	if ps.grow {
		a.grown = min(max(avail/(w10/100*13*float32(f.Cols)), 1), maxGrow)
		size *= a.grown
	}
	if ps.look {
		size *= max(min(avail/(w10/100*13*float32(f.Cols)), 1), minLook)
	}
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
	ps.view.auto, ps.view.most = 0, 0
	if overflow {
		ps.view.most = float32(used - fit)
		end := used
		if f.Cursor != nil {
			end = min(end, max(fit, f.Cursor.Y+max(1, fit/2)))
		}
		ps.view.auto = float32(end - fit)
		top := ps.view.now()
		if back {
			top = 0
		}
		y = rect.Y + rect.H - pad - (float32(fit)+top)*cellH
		ps.shownFrom = int(top + 0.5)
		ps.shownTo = ps.shownFrom + fit
	}
	if back {
		y -= ps.view.part * cellH
		f.Lines = append(f.Lines, f.Below)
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
				n = i + 1
				break
			}
		}
	}
	for _, im := range f.Images {
		n = max(n, min(int(math.Ceil(im.Y+im.H-0.01)), len(f.Lines)))
	}
	return n
}

var refusedPicture = map[string]string{
	dc.PictureNoRight: "No right to see this picture",
	dc.PictureGone:    "This picture is gone",
	dc.PictureNotOne:  "This is not a picture",
	dc.PictureTooMuch: "Too many pictures at once",
}

const refusedSize = 13

func drawRefused(pt *ui.Painter, r ui.Rect, why string, s *Style) {
	words := refusedPicture[why]
	if words == "" {
		words = "No picture"
	}
	pt.Fill(r, s.Raised, 6)
	pt.Stroke(r, s.Line2, 6, 1)
	sp := ui.Span{Text: words, Font: UIFont, Size: min(refusedSize, (r.H-2)*0.72), Color: s.Text2}
	w, h := pt.MeasureText(0, sp)
	top := r.Y + (r.H-h)/2 - (refusedSize-sp.Size)*0.35
	icon := loadSVG("assets/icons/image-off.svg")
	const gap = 8
	side := min(18, r.H-4)
	wide := w + side + gap
	if wide+2*gap <= r.W && icon != nil && side >= 12 {
		left := r.X + (r.W-wide)/2
		pt.Icon(icon, ui.Rect{X: left, Y: r.Y + (r.H-side)/2, W: side, H: side}, s.Text2)
		pt.RichText(left+side+gap, top, 0, sp)
		return
	}
	if w+2*gap <= r.W {
		pt.RichText(r.X+(r.W-w)/2, top, 0, sp)
		return
	}
	if icon != nil {
		size := min(side, r.W*0.7, r.H*0.7)
		pt.Icon(icon, ui.Rect{X: r.X + (r.W-size)/2, Y: r.Y + (r.H-size)/2, W: size, H: size}, s.Text2)
	}
}

func drawPicture(pt *ui.Painter, x, y float32, im termview.Image, cellW, cellH float32, s *Style) {
	if why := im.Picture.Refused(); why != "" {
		drawRefused(pt, ui.Rect{X: x + float32(im.X)*cellW, Y: y + float32(im.Y)*cellH, W: float32(im.W) * cellW, H: float32(im.H) * cellH}, why, s)
		return
	}
	img := im.Picture.Image()
	if img == nil {
		return
	}
	bm, _ := im.Picture.Cache.(*ui.Bitmap)
	if bm == nil {
		bm = ui.NewBitmap(img)
		im.Picture.Cache = bm
	}
	pt.ImageRegion(bm,
		ui.Rect{X: float32(im.SrcX), Y: float32(im.SrcY), W: float32(im.SrcW), H: float32(im.SrcH)},
		ui.Rect{X: x + float32(im.X)*cellW, Y: y + float32(im.Y)*cellH, W: float32(im.W) * cellW, H: float32(im.H) * cellH},
		ui.ImageOptions{})
}

func drawFrame(pt *ui.Painter, x, y float32, f termview.Frame, size, cellW, cellH, textY float32, s *Style) {
	scale := pt.Scale()
	if scale <= 0 {
		scale = 1
	}
	snap := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
	colX := func(c int) float32 { return snap(x + float32(c)*cellW) }
	cellOf := func(row int, run termview.Run) ui.Rect {
		ly := y + float32(row)*cellH
		x0, x1, y0, y1 := colX(run.Col), colX(run.Col+run.Cells), snap(ly), snap(ly+cellH)
		return ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	for row, line := range f.Lines {
		for _, run := range line.Runs {
			if run.Bg != nil {
				pt.Fill(cellOf(row, run), col(run.Bg), 0)
			}
		}
	}
	for _, im := range f.Images {
		if im.Behind {
			drawPicture(pt, x, y, im, cellW, cellH, s)
		}
	}
	for row, line := range f.Lines {
		ly := y + float32(row)*cellH
		for _, run := range line.Runs {
			drawTextLines(pt, cellOf(row, run), run)
			run.Text = plainSymbol(run.Text)
			r, n := utf8.DecodeRuneInString(run.Text)
			if n == len(run.Text) && drawn(r) {
				drawBox(pt, r, cellOf(row, run), inkOf(run))
				continue
			}
			if strings.TrimLeft(run.Text, " ") == "" {
				continue
			}
			cell := cellOf(row, run)
			sp := ui.Span{Text: run.Text, Font: MonoFont, Size: size, Color: inkOf(run), Italic: run.Italic}
			if run.Bold {
				sp.Weight = 700
			}
			if unicode.Is(unicode.Co, r) {
				drawSymbol(pt, cell, sp)
				continue
			}
			if moreRunes[r] && run.Cells == 1 {
				sp.Font, sp.Weight = moreFont, 0
			}
			pt.RichText(cell.X, ly+textY, 0, sp)
		}
	}
	for _, im := range f.Images {
		if !im.Behind {
			drawPicture(pt, x, y, im, cellW, cellH, s)
		}
	}
	for row, line := range f.Lines {
		ly := y + float32(row)*cellH
		if line.SelTo > line.SelFrom {
			pt.Fill(ui.Rect{X: x + float32(line.SelFrom)*cellW, Y: ly, W: float32(line.SelTo-line.SelFrom) * cellW, H: cellH}, ui.Color{R: s.Accent.R, G: s.Accent.G, B: s.Accent.B, A: 80}, 2)
		}
	}
	if cur := f.Cursor; cur != nil {
		drawCursor(pt, ui.Rect{X: x + float32(cur.X)*cellW, Y: y + float32(cur.Y)*cellH, W: max(cellW, 2), H: cellH}, cur)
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

func (a *App) termInput(r Route, p Pane, ps *paneState, ev ui.InputEvent) {
	t := p.Term()
	switch ev.Kind {
	case ui.InputText:
		if ev.Text == ps.keyText && ps.keyText != "" {
			ps.keyText = ""
			return
		}
		ps.keyText = ""
		if ev.Text != "" && ev.Mods&(ui.Ctrl|ui.Super) == 0 && !a.prefixKey(r, ev.Text) {
			ps.follow(t)
			p.Send(t.Text(ev.Text))
		}
	case ui.InputKeyDown:
		if ev.Mods&ui.Super != 0 || a.chordAction(ev) != "" {
			return
		}
		if k, ok := keyEvent(ev); ok {
			ps.follow(t)
			p.Send(t.Key(k))
			return
		}
		if txt := keyText(ev); txt != "" {
			ps.keyText = txt
			if a.prefixKey(r, txt) {
				return
			}
			ps.follow(t)
			p.Send(t.Text(txt))
		}
	case ui.InputScroll:
		ps.scroll = paneScroll{}
		cx, cy := ps.cellAt(ev.X, ev.Y)
		ps.turn -= ev.DY / 18
		lines := int(ps.turn)
		ps.turn -= float32(lines)
		if b := t.Wheel(lines, cx, cy); len(b) > 0 {
			p.Send(b)
		}
		a.redraw()
	case ui.InputPointerDown:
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
		ps.tapped, ps.tapTouch = ev.Button == 0 && !ev.Canceled, isTouch(ev)
		if ps.tapTouch && ps.tapped {
			x, y := ps.cellAt(ev.X, ev.Y)
			ps.tapCell = [2]int{x, y}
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

func (a *App) paneReply(c *ui.Context, s *Style, r Route) {
	ag, _ := a.agentOf(r.Machine, r.Session, r.Window)
	if ag == nil || ag.Harness != "" && a.viewOnly(r.Machine) {
		return
	}
	a.composer(c, s, r, ag, nil, func() {})
}

func (a *App) offlineLine(c *ui.Context, s *Style, p Pane) bool {
	if p.Err() != Offline {
		return false
	}
	words := Offline + " Retrying."
	if waiting, _ := p.Unsent(); waiting > 0 {
		words = Offline + " Keys wait."
	}
	s.Txt(c, words, fontSubhead, s.Need).SingleLine().Ellipsis("...")
	return true
}

func (a *App) tightOffline(c *ui.Context, s *Style, p Pane) {
	if p.Err() == Offline {
		ui.Row(c.Key("offline")).PaddingX(18).Shrink(0).Children(func() { a.offlineLine(c, s, p) })
	}
}

func (a *App) unsentKeys(c *ui.Context, s *Style, p Pane) {
	_, late := p.Unsent()
	if late == 0 {
		return
	}
	words := "Some of your typing possibly did not reach the pane."
	if a.tightTyping() {
		a.unsentLine(c, s, p, words)
		return
	}
	ui.Column(c.Key("unsent-keys")).Margin(4, 12, 8, 12).Padding(12, 16).Gap(10).Radius(appui.PhoneSelRadius).Background(s.Well).Shrink(0).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Shrink(0)
			s.Txt(c, words, s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			a.unsentButtons(c, s, p, 48)
		})
	})
}

func (a *App) unsentLine(c *ui.Context, s *Style, p Pane, words string) {
	ui.Row(c.Key("unsent-keys")).PaddingX(16).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		s.Txt(c, words, s.Type.Meta, s.Need).SingleLine().Ellipsis("...").Grow(1).Basis(0)
		a.unsentButtons(c, s, p, 36)
	})
}

func (a *App) unsentButtons(c *ui.Context, s *Style, p Pane, height float32) {
	if s.Pill(c.Key("drop"), "Discard", btnGhost, height).KeepFocus().Clicked() {
		p.DropUnsent()
	}
	if s.Pill(c.Key("send"), "Send now", btnSecondary, height).KeepFocus().Disabled(p.Err() != "").DimDisabled(true).Clicked() {
		p.SendUnsent()
	}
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
