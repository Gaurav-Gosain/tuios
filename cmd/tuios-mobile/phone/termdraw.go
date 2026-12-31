package phone

import (
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"golang.org/x/image/font/sfnt"
	units "golang.org/x/image/math/fixed"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	maxGrow    = 1.45
	minLook    = 0.35
	closeFit   = 0.75
	iconWide   = 1.55
	termSize   = 14
	termLarge  = 18
	roomyCols  = 80
	roomyRows  = 30
	roomyHeads = 180
	termLine   = 18.0 / 13.0
	termPad    = 14
	probe      = "MMMMMMMMMM"
)

type shapeKey struct {
	text string
	face uint8
}

type faces struct {
	size   float32
	scale  float32
	w10    float32
	cellW  float32
	cellH  float32
	base   float32
	mono   [4]s.Attr
	more   s.Attr
	shaped map[shapeKey]*ui.TextLayout
}

func faceAt(size float32) s.Attr { return s.Of(s.Font(MonoFont), s.FontSize(size)) }

func (f *faces) set(pt *ui.Painter, size float32) {
	sc := pt.Scale()
	if f.size == size && f.scale == sc && f.cellW > 0 {
		return
	}
	w10 := f.w10
	*f = faces{size: size, scale: sc, w10: w10, cellH: termLine * size}
	for i := range f.mono {
		face := faceAt(size)
		if i&1 != 0 {
			face = s.Of(face, s.FontWeight(700))
		}
		if i&2 != 0 {
			face = s.Of(face, s.Italic(true))
		}
		f.mono[i] = face
	}
	f.more = s.Of(s.Font(moreFont), s.FontSize(size))
	f.cellW = pt.ShapeText(probe, f.mono[0], 0).Width / float32(len(probe))
	m := ui.Font{Family: MonoFont, Size: size}.Metrics()
	f.base = f.cellH/2 + (m.Ascent-m.Descent)/2
}

func (f *faces) index(run termview.Run, first rune) uint8 {
	if first >= 0x2010 && run.Cells == 1 && terminalFonts() == nil && moreRunes[first] {
		return 4
	}
	var i uint8
	if run.Bold {
		i |= 1
	}
	if run.Italic {
		i |= 2
	}
	return i
}

func (f *faces) attr(idx uint8) s.Attr {
	if idx == 4 {
		return f.more
	}
	return f.mono[idx]
}

func (f *faces) shape(pt *ui.Painter, run termview.Run, first rune) *ui.TextLayout {
	idx := f.index(run, first)
	k := shapeKey{text: run.Text, face: idx}
	if l := f.shaped[k]; l != nil {
		return l
	}
	l := pt.ShapeText(run.Text, f.attr(idx), 0)
	if f.shaped == nil {
		f.shaped = make(map[shapeKey]*ui.TextLayout, 128)
	} else if len(f.shaped) >= 512 {
		clear(f.shaped)
	}
	k.text = l.Params.Text
	f.shaped[k] = l
	return l
}

func paintLine(pt *ui.Painter, l *ui.TextLayout, x, y float32, c s.Color) {
	if len(l.Lines) > 0 {
		pt.Text(l, x, y-l.Lines[0].Baseline, c)
	}
}

type inkBox struct{ left, top, right, bottom float32 }

var symbolInks sync.Map

func symbolInk(r rune) inkBox {
	if b, ok := symbolInks.Load(r); ok {
		return b.(inkBox)
	}
	b := inkBox{top: -0.75, right: 1, bottom: 0.15}
	if f := symbols(); f != nil {
		var buf sfnt.Buffer
		const em = 1024
		if i, err := f.GlyphIndex(&buf, r); err == nil && i != 0 {
			if g, _, err := f.GlyphBounds(&buf, i, units.I(em), 0); err == nil && !g.Empty() {
				of := func(v units.Int26_6) float32 { return float32(v) / 64 / em }
				b = inkBox{of(g.Min.X), of(g.Min.Y), of(g.Max.X), of(g.Max.Y)}
			}
		}
	}
	symbolInks.Store(r, b)
	return b
}

func drawSymbol(pt *ui.Painter, cell ui.Rect, room float32, r rune, size float32, c s.Color) {
	_ = terminalFonts()
	ink := symbolInk(r)
	wide, high := ink.right-ink.left, ink.bottom-ink.top
	if 0xe0c0 <= r && r <= 0xe0d7 {
		size = cell.H
		kx, ky := cell.W/(wide*size), cell.H/(high*size)
		l := pt.ShapeText(string(r), s.Of(s.Font(symbolsFont), s.FontSize(size)), 0)
		pt.Clip(cell, 0, func() {
			pt.Transform(ui.Scaling(kx, ky).Then(ui.Translation(cell.X-ink.left*size*kx, cell.Y-ink.top*size*ky)), func() { paintLine(pt, l, 0, 0, c) })
		})
		return
	}
	if room > 1 {
		room = iconWide
	}
	size = min(size, room*cell.W/wide, cell.H/high)
	x := cell.X + max(0, cell.W-wide*size)/2
	l := pt.ShapeText(string(r), s.Of(s.Font(symbolsFont), s.FontSize(size)), 0)
	paintLine(pt, l, x-ink.left*size, cell.Y+cell.H/2-(ink.top+ink.bottom)/2*size, c)
}

func roomFor(line termview.Line, i, cols int) float32 {
	run := line.Runs[i]
	end := run.Col + run.Cells
	if end >= cols {
		return 1
	}
	for _, next := range line.Runs[i+1:] {
		if next.Col == end {
			if strings.HasPrefix(next.Text, " ") {
				return 2
			}
			return 1
		}
	}
	return 2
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

func (v *paneView) paint(pt *ui.Painter, rect ui.Rect, f termview.Frame) {
	ps, t := &v.ps, v.p.Term()
	bg := tone.Pane
	pt.Fill(rect, bg, 0)
	if f.Cols <= 0 || f.Rows <= 0 {
		return
	}
	if v.faces.w10 <= 0 {
		v.faces.w10 = pt.ShapeText(probe, faceAt(10), 0).Width / 100
	}
	w10 := v.faces.w10
	if w10 <= 0 {
		return
	}
	avail := rect.W - 2*termPad
	size := float32(termSize)
	if ps.roomy {
		tall := (v.win.Peek().Height - roomyHeads) / (roomyRows * termLine)
		size = max(min(avail/(roomyCols*w10), tall, termLarge), termSize)
	}
	size *= v.a.term.scale.Peek()
	var w, h float32
	if v.ahead != nil {
		w, h = v.ahead()
	}
	ps.fitCols = int((avail + w) / (w10 * size))
	lift := ui.Untrack(func() float32 { return v.a.lifted(v.r) }) + v.over.LayoutBounds().H + v.notices.LayoutBounds().H
	pad := min(float32(termPad), max(0, (rect.H-termLine*size-1)/2))
	ps.fitRows = int((rect.H + h + lift - 2*pad) / (termLine * size))
	whole := rect
	if over := max(0, ui.Untrack(func() float32 { return v.a.covered(v.r) })-termPad/2); over > 0 && rect.H-over > termLine*size+1 {
		rect.Y, rect.H = rect.Y+over, rect.H-over
		pad = min(pad, (rect.H-termLine*size-1)/2)
	}
	fill := avail / (w10 * termSize * float32(f.Cols))
	if ps.grow {
		ps.grown = min(max(fill, 1), maxGrow)
		size *= ps.grown
	}
	if ps.look {
		size *= max(min(fill, 1), minLook)
	} else if fill < 1 && fill >= closeFit && !(v.a.fits(v.r.key()) && v.a.inUse()) {
		size *= fill
	}
	if ps.gridSize > 0 {
		if f.Cols == ps.cols && f.Rows == ps.rows && v.a.term.scale.Peek() == ps.gridScale {
			size = ps.gridSize
		} else {
			ps.gridSize = 0
		}
	}
	v.faces.set(pt, size)
	cellW, cellH := v.faces.cellW, v.faces.cellH
	ps.cellW, ps.cellH, ps.cols, ps.rows = cellW, cellH, f.Cols, f.Rows
	ps.followCursor(f, avail)
	x := rect.X + termPad - ps.panX
	used := usedRows(f)
	overflow := cellH*float32(used) > rect.H-2*pad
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
		if v.find.at != nil && !back {
			for i, line := range f.Lines {
				if line.SelFrom < line.SelTo {
					if i < end-fit || i >= end {
						ps.view.auto = float32(max(0, min(used-fit, i-fit/2)))
					}
					break
				}
			}
		}
		top := ps.view.now()
		if back {
			top = 0
		}
		if !back {
			y = rect.Y + rect.H - pad - (float32(fit)+top)*cellH
		}
		ps.shownFrom = int(top + 0.5)
		ps.shownTo = ps.shownFrom + fit
	}
	if back {
		y -= ps.view.part * cellH
		f.Lines = append(f.Lines, f.Below)
	}
	ps.offX, ps.offY = x-whole.X, y-whole.Y
	ps.caret = ui.Rect{X: ps.offX, Y: ps.offY, W: 1, H: cellH}
	if cur := f.Cursor; cur != nil {
		ps.caret.X += float32(cur.X) * cellW
		ps.caret.Y += float32(cur.Y) * cellH
	}
	moves := ps.view.now() != float32(int(ps.view.now())) || back && ps.view.part != 0
	inside := rect
	if overflow && !moves {
		inside.Y = max(rect.Y, y+float32(ps.shownFrom)*cellH) + 0.5
		inside.H = rect.Y + rect.H - inside.Y
	}
	v.drawFrame(pt, inside, x, y, f)
	v.drawCompose(pt, whole, bg)
	if overflow && moves {
		edge, angle := rect, float32(180)
		edge.H = 40
		if back || ps.shownFrom == 0 {
			edge.Y, angle = rect.Y+rect.H-edge.H, 0
		}
		pt.FillGradient(edge, ui.LinearGradient{From: bg, To: bg.Alpha(0), Angle: angle}, 0)
	}
}

func (v *paneView) drawCompose(pt *ui.Painter, rect ui.Rect, bg s.Color) {
	if v.compose == "" {
		return
	}
	l := pt.ShapeText(v.compose, v.faces.mono[0], 0)
	at := v.ps.caret
	box := ui.Rect{X: min(rect.X+at.X, rect.X+rect.W-termPad-l.Width), Y: rect.Y + at.Y, W: l.Width, H: at.H}
	pt.Fill(box, bg, 0)
	paintLine(pt, l, box.X, box.Y+v.faces.base, tone.Text)
	line := max(1, box.H/14)
	pt.Fill(ui.Rect{X: box.X, Y: box.Y + box.H - line, W: box.W, H: line}, tone.Accent, 0)
	pt.Fill(ui.Rect{X: box.X + box.W, Y: box.Y, W: 2, H: box.H}, tone.Accent, 1)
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

func drawRefused(pt *ui.Painter, r ui.Rect, why string) {
	words := refusedPicture[why]
	if words == "" {
		words = "No picture"
	}
	pt.Fill(r, tone.Raised, 6)
	pt.Border(r, tone.Line2, 1, 6)
	size := min(refusedSize, (r.H-2)*0.72)
	l := pt.ShapeText(words, s.Of(s.Font(UIFont), s.FontSize(size)), 0)
	base := r.Y + (r.H+ui.Font{Family: UIFont, Size: size}.Metrics().CapHeight)/2
	icon := loadSVG("assets/icons/image-off.svg")
	const gap = 8
	side := min(18, r.H-4)
	wide := l.Width + side + gap
	if wide+2*gap <= r.W && icon != nil && side >= 12 {
		left := r.X + (r.W-wide)/2
		pt.Icon(icon, ui.Rect{X: left, Y: r.Y + (r.H-side)/2, W: side, H: side}, tone.Text2)
		paintLine(pt, l, left+side+gap, base, tone.Text2)
		return
	}
	if l.Width+2*gap <= r.W {
		paintLine(pt, l, r.X+(r.W-l.Width)/2, base, tone.Text2)
		return
	}
	if icon != nil {
		size := min(side, r.W*0.7, r.H*0.7)
		pt.Icon(icon, ui.Rect{X: r.X + (r.W-size)/2, Y: r.Y + (r.H-size)/2, W: size, H: size}, tone.Text2)
	}
}

func drawPicture(pt *ui.Painter, x, y float32, im termview.Image, cellW, cellH float32) {
	at := ui.Rect{X: x + float32(im.X)*cellW, Y: y + float32(im.Y)*cellH, W: float32(im.W) * cellW, H: float32(im.H) * cellH}
	if why := im.Picture.Refused(); why != "" {
		drawRefused(pt, at, why)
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
	pt.ImageRegion(bm, ui.Rect{X: float32(im.SrcX), Y: float32(im.SrcY), W: float32(im.SrcW), H: float32(im.SrcH)}, at)
}

func (v *paneView) drawFrame(pt *ui.Painter, bounds ui.Rect, x, y float32, f termview.Frame) {
	cellW, cellH := v.faces.cellW, v.faces.cellH
	clear(v.ps.rtl)
	v.ps.rtl = v.ps.rtl[:0]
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
	firstRow, lastRow := 0, len(f.Lines)
	if cellH > 0 {
		firstRow = max(0, int(math.Floor(float64((bounds.Y-y)/cellH))))
		lastRow = min(len(f.Lines), int(math.Ceil(float64((bounds.Y+bounds.H-y)/cellH))))
	}
	for row := firstRow; row < lastRow; row++ {
		for _, run := range f.Lines[row].Runs {
			if run.Bg != nil {
				pt.Fill(cellOf(row, run), col(run.Bg), 0)
			}
		}
	}
	for _, im := range f.Images {
		if im.Behind {
			drawPicture(pt, x, y, im, cellW, cellH)
		}
	}
	for row := firstRow; row < lastRow; row++ {
		line := f.Lines[row]
		base := y + float32(row)*cellH + v.faces.base
		for i := 0; i < len(line.Runs); i++ {
			run := line.Runs[i]
			r, n := utf8.DecodeRuneInString(run.Text)
			if run.Cells == 1 && arabicLetter(r) {
				if span, count := v.arabic(pt, row, line.Runs[i:]); count > 0 {
					v.ps.rtl = append(v.ps.rtl, span)
					run.Cells = count
					drawTextLines(pt, cellOf(row, run), run)
					span.draw(pt, x, base, cellW, inkOf(run))
					i += count - 1
					continue
				}
			}
			cell := cellOf(row, run)
			drawTextLines(pt, cell, run)
			if r >= 0x2010 {
				run.Text = plainSymbol(run.Text)
				r, n = utf8.DecodeRuneInString(run.Text)
			}
			switch {
			case n == len(run.Text) && drawn(r):
				drawBox(pt, r, cell, inkOf(run))
			case strings.TrimLeft(run.Text, " ") == "":
			case unicode.Is(unicode.Co, r):
				drawSymbol(pt, cell, roomFor(line, i, f.Cols), r, v.faces.size, inkOf(run))
			default:
				paintLine(pt, v.faces.shape(pt, run, r), cell.X, base, inkOf(run))
			}
		}
	}
	for _, im := range f.Images {
		if !im.Behind {
			drawPicture(pt, x, y, im, cellW, cellH)
		}
	}
	for row := firstRow; row < lastRow; row++ {
		line := f.Lines[row]
		if line.SelTo > line.SelFrom {
			v.ps.selectionRanges(row, line.SelFrom, line.SelTo, func(lo, hi float32) {
				pt.Fill(ui.Rect{X: x + lo*cellW, Y: y + float32(row)*cellH, W: (hi - lo) * cellW, H: cellH}, tone.Accent.Alpha(0.31), 2)
			})
		}
	}
	if cur := f.Cursor; cur != nil && v.compose == "" {
		cell := ui.Rect{X: x + float32(cur.X)*cellW, Y: y + float32(cur.Y)*cellH, W: max(cellW, 2), H: cellH}
		var joined *rtlSpan
		for i, p := range v.ps.rtl {
			if p.row == cur.Y && cur.X >= p.from && cur.X < p.to {
				joined = &v.ps.rtl[i]
				j := cur.X - p.from
				cell.X = x + p.edges[j+1]*cellW
				cell.W = max(2, (p.edges[j]-p.edges[j+1])*cellW)
				v.ps.caret.X = v.ps.offX + p.edges[j+1]*cellW
				break
			}
		}
		if !ui.Untrack(v.chosen) {
			drawCursor(pt, cell, cur, tone.Text3.Alpha(0.5))
			return
		}
		paint, ink := tone.PrimBg, tone.PrimFg
		if cur.Color != nil {
			paint, ink = col(cur.Color), tone.Pane
		}
		if !drawCursor(pt, cell, cur, paint) || cur.Y >= len(f.Lines) {
			return
		}
		if joined != nil {
			pt.Clip(cell, 0, func() { joined.draw(pt, x, cell.Y+v.faces.base, cellW, ink) })
			return
		}
		if run, ok := runAt(f.Lines[cur.Y], cur.X); ok {
			r, _ := utf8.DecodeRuneInString(run.Text)
			paintLine(pt, v.faces.shape(pt, run, r), cell.X, cell.Y+v.faces.base, ink)
		}
	}
}

func (ps *paneState) cellAt(x, y float32) (int, int) {
	if ps.cellW <= 0 || ps.cellH <= 0 {
		return 0, 0
	}
	u := (x - ps.offX) / ps.cellW
	cx := int(u)
	cy := int((y - ps.offY) / ps.cellH)
	for _, p := range ps.rtl {
		if p.row != cy || cx < p.from || cx >= p.to {
			continue
		}
		for i, left := range p.edges[1:] {
			if u >= left {
				return p.from + i, cy
			}
		}
	}
	return min(max(cx, 0), ps.cols-1), min(max(cy, 0), ps.rows-1)
}
