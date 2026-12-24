package phone

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	maxGrow  = 1.45
	minLook  = 0.35
	termSize = 13
	termLine = 18.0 / 13.0
	termPad  = 10
	probe    = "MMMMMMMMMM"
)

type faces struct {
	size  float32
	cellW float32
	cellH float32
	base  float32
	mono  [4]s.Attr
	more  s.Attr
}

func faceAt(size float32) s.Attr { return s.Of(s.Font(MonoFont), s.FontSize(size)) }

func (f *faces) set(pt *ui.Painter, size float32) {
	if f.size == size && f.cellW > 0 {
		return
	}
	*f = faces{size: size, cellH: termLine * size}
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

func (f *faces) of(run termview.Run, first rune) s.Attr {
	if moreRunes[first] && run.Cells == 1 {
		return f.more
	}
	i := 0
	if run.Bold {
		i |= 1
	}
	if run.Italic {
		i |= 2
	}
	return f.mono[i]
}

func paintLine(pt *ui.Painter, l *ui.TextLayout, x, y float32, c s.Color) {
	if len(l.Lines) > 0 {
		pt.Text(l, x, y-l.Lines[0].Baseline, c)
	}
}

func drawSymbol(pt *ui.Painter, cell ui.Rect, text string, c s.Color) {
	l := pt.ShapeText(text, s.Of(s.Font(symbolsFont), s.FontSize(cell.W)), 0)
	m := ui.Font{Family: symbolsFont, Size: cell.W}.Metrics()
	pt.Clip(cell, 0, func() {
		paintLine(pt, l, cell.X+(cell.W-l.Width)/2, cell.Y+(cell.H+m.Ascent-m.Descent)/2, c)
	})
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
	if ps.flush {
		bg = tone.Ground
	}
	pt.Fill(rect, bg, 0)
	if f.Cols <= 0 || f.Rows <= 0 {
		return
	}
	w10 := pt.ShapeText(probe, faceAt(10), 0).Width / 100
	if w10 <= 0 {
		return
	}
	size := termSize * v.a.term.scale.Peek()
	avail := rect.W - 2*termPad
	ps.fitCols = int(avail / (w10 * size))
	lift := ui.Untrack(func() float32 { return v.a.lifted(v.r) }) + v.over.LayoutBounds().H
	ps.fitRows = int((rect.H + lift - 2*termPad) / (termLine * size))
	fill := avail / (w10 * termSize * float32(f.Cols))
	if ps.grow {
		ps.grown = min(max(fill, 1), maxGrow)
		size *= ps.grown
	}
	if ps.look {
		size *= max(min(fill, 1), minLook)
	}
	v.faces.set(pt, size)
	cellW, cellH := v.faces.cellW, v.faces.cellH
	ps.cellW, ps.cellH, ps.cols, ps.rows = cellW, cellH, f.Cols, f.Rows
	ps.followCursor(f, avail)
	x := rect.X + termPad - ps.panX
	used := usedRows(f)
	overflow := cellH*float32(used) > rect.H-2*termPad
	back := t.Offset() > 0
	fit := int((rect.H - 2*termPad) / cellH)
	y := rect.Y + termPad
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
		y = rect.Y + rect.H - termPad - (float32(fit)+top)*cellH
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
		v.drawFrame(pt, x, y, f)
		v.drawCompose(pt, rect, bg)
		if overflow {
			edge, angle := rect, float32(180)
			edge.H = 40
			if back || ps.shownFrom == 0 {
				edge.Y, angle = rect.Y+rect.H-edge.H, 0
			}
			pt.FillGradient(edge, ui.LinearGradient{From: bg, To: bg.Alpha(0), Angle: angle}, 0)
		}
	})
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

func (v *paneView) drawFrame(pt *ui.Painter, x, y float32, f termview.Frame) {
	cellW, cellH := v.faces.cellW, v.faces.cellH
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
			drawPicture(pt, x, y, im, cellW, cellH)
		}
	}
	for row, line := range f.Lines {
		base := y + float32(row)*cellH + v.faces.base
		for _, run := range line.Runs {
			cell := cellOf(row, run)
			drawTextLines(pt, cell, run)
			run.Text = plainSymbol(run.Text)
			r, n := utf8.DecodeRuneInString(run.Text)
			switch {
			case n == len(run.Text) && drawn(r):
				drawBox(pt, r, cell, inkOf(run))
			case strings.TrimLeft(run.Text, " ") == "":
			case unicode.Is(unicode.Co, r):
				drawSymbol(pt, cell, run.Text, inkOf(run))
			default:
				paintLine(pt, pt.ShapeText(run.Text, v.faces.of(run, r), 0), cell.X, base, inkOf(run))
			}
		}
	}
	for _, im := range f.Images {
		if !im.Behind {
			drawPicture(pt, x, y, im, cellW, cellH)
		}
	}
	for row, line := range f.Lines {
		if line.SelTo > line.SelFrom {
			pt.Fill(ui.Rect{X: x + float32(line.SelFrom)*cellW, Y: y + float32(row)*cellH, W: float32(line.SelTo-line.SelFrom) * cellW, H: cellH}, tone.Accent.Alpha(0.31), 2)
		}
	}
	if cur := f.Cursor; cur != nil && v.compose == "" {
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
