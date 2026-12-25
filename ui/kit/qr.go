package kit

import (
	"rsc.io/qr"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var slotQRAlt = ui.DefineSlot("qr.alt", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})

const (
	qrQuiet    = 4
	qrQuietMin = 2
)

// QR shows text as a QR code, sized to fit, in black on white whatever the
// theme, so a phone reads it. It keeps the quiet zone around the code. When
// the code does not fit it says so in words.
type QR struct {
	ID   hit.ID
	Name string
	Text string
	// Level is the error correction: qr.L (the zero value), qr.M, qr.Q or
	// qr.H.
	Level qr.Level

	text  string
	level qr.Level
	code  *qr.Code
	err   error
	shown cell.Rect
	grid  []uint8
	gridW int
	gridH int
	gridK int
	gridQ int
}

func (q *QR) encode() {
	if q.code != nil && q.text == q.Text && q.level == q.Level || q.err != nil && q.text == q.Text {
		return
	}
	q.text, q.level = q.Text, q.Level
	q.code, q.err = qr.Encode(q.Text, q.Level)
	q.grid = q.grid[:0]
	q.gridW, q.gridH, q.gridK, q.gridQ = 0, 0, 0, 0
}

// Modules is the size of the code in modules, without the quiet zone, or 0
// when the text does not fit in a QR code.
func (q *QR) Modules() int {
	q.encode()
	if q.code == nil {
		return 0
	}
	return q.code.Size
}

func (q *QR) fit(w, h int) (scale, quiet int) {
	for _, quiet := range [2]int{qrQuiet, qrQuietMin} {
		n := q.code.Size + 2*quiet
		k := min(w/n, 2*h/n)
		if k >= 1 {
			return k, quiet
		}
	}
	return 0, 0
}

// Size is the cells the code takes inside at most w by h cells.
func (q *QR) Size(f *ui.Frame, w, h int) (cw, ch int) {
	q.encode()
	if q.code == nil {
		return min(w, 24), min(h, 1)
	}
	k, quiet := q.fit(w, h)
	if k == 0 {
		return min(w, 24), min(h, 1)
	}
	n := (q.code.Size + 2*quiet) * k
	return n, (n + 1) / 2
}

// Draw draws the code in r, centred.
func (q *QR) Draw(f *ui.Frame, r cell.Rect) {
	q.shown = cell.Rect{}
	if r.Empty() || r.Intersect(f.ClipRect()).Empty() {
		return
	}
	q.encode()
	defer q.report(f, r)
	k, quiet := 0, 0
	if q.code != nil {
		k, quiet = q.fit(r.W, r.H)
	}
	if k == 0 {
		msg := "The QR code does not fit here."
		if q.code == nil {
			msg = "The text is too long for a QR code."
		}
		f.TextCut(r.X, r.Y+(r.H-1)/2, msg, f.Style(slotQRAlt, 0), r.W)
		return
	}
	n := (q.code.Size + 2*quiet) * k
	w, h := n, (n+1)/2
	at := cell.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}
	q.shown = at
	if q.ID != 0 {
		f.Region(hit.Region{ID: q.ID, Rect: at, Kind: hit.Area})
	}
	clip := at.Intersect(f.ClipRect())
	if clip.Empty() {
		return
	}
	if q.gridW != w || q.gridH != h || q.gridK != k || q.gridQ != quiet || len(q.grid) != w*h {
		if cap(q.grid) < w*h {
			q.grid = make([]uint8, w*h)
		} else {
			q.grid = q.grid[:w*h]
		}
		size := q.code.Size
		for cy := range h {
			my0, my1 := (cy*2)/k-quiet, (cy*2+1)/k-quiet
			has0 := my0 >= 0 && my0 < size
			has1 := cy*2+1 < n && my1 >= 0 && my1 < size
			row := q.grid[cy*w : (cy+1)*w]
			for cx := range w {
				mx := cx/k - quiet
				var v uint8
				if mx >= 0 && mx < size {
					if has0 && q.code.Black(mx, my0) {
						v |= 1
					}
					if has1 && q.code.Black(mx, my1) {
						v |= 2
					}
				}
				row[cx] = v
			}
		}
		q.gridW, q.gridH, q.gridK, q.gridQ = w, h, k, quiet
	}
	var palette [4]cell.Cell
	if f.Depth() == token.NoColor {
		for i, r := range qrBlockRunes {
			palette[i] = cell.Cell{Rune: uint32(r), Width: 1}
		}
	} else {
		dark, light := qrColors(f.Depth())
		tab := f.Buf.Tab
		for i := range palette {
			top, bot := light, light
			if i&1 != 0 {
				top = dark
			}
			if i&2 != 0 {
				bot = dark
			}
			palette[i] = cell.Cell{Rune: '▀', Style: tab.Style(cell.Style{Fg: top, Bg: bot}), Width: 1}
		}
	}
	y0, y1 := clip.Y, clip.Y+clip.H
	x0, x1 := clip.X, clip.X+clip.W
	b := f.Buf
	sx0 := x0 - at.X
	for yy := y0; yy < y1; yy++ {
		drow := b.Row(yy)
		if x0 > 0 && drow[x0].Width == 0 {
			drow[x0-1] = cell.BlankStyle(drow[x0-1].Style)
		}
		src := q.grid[(yy-at.Y)*w+sx0:]
		seg := drow[x0:x1]
		for i := range seg {
			seg[i] = palette[src[i]]
		}
		if x1 < b.W && drow[x1].Width == 0 {
			drow[x1] = cell.BlankStyle(drow[x1].Style)
		}
		b.Dirty[yy>>6] |= 1 << (uint(yy) & 63)
	}
}

var qrBlockRunes = [4]rune{'█', '▄', '▀', ' '}

func qrColors(d token.Depth) (dark, light cell.Color) {
	switch d {
	case token.Color16, token.NoColor:
		return cell.ANSI(0), cell.ANSI(15)
	case token.Color256:
		return cell.Index(16), cell.Index(231)
	}
	return cell.RGB(0, 0, 0), cell.RGB(255, 255, 255)
}

func (q *QR) report(f *ui.Frame, r cell.Rect) {
	if !f.Reporting() {
		return
	}
	nd := ui.Node{ID: q.ID, Name: q.Name, Kind: "qr", Label: "QR code", Value: q.Text, Rect: r, Cursor: -1}
	f.Report(&nd)
}
