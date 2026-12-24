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
}

func (q *QR) encode() {
	if q.code != nil && q.text == q.Text && q.level == q.Level || q.err != nil && q.text == q.Text {
		return
	}
	q.text, q.level = q.Text, q.Level
	q.code, q.err = qr.Encode(q.Text, q.Level)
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
	q.encode()
	q.shown = cell.Rect{}
	if r.Empty() {
		return
	}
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
	dark, light := qrColors(f.Depth())
	tab := f.Buf.Tab
	var ids [4]uint16
	for i := range ids {
		top, bot := light, light
		if i&1 != 0 {
			top = dark
		}
		if i&2 != 0 {
			bot = dark
		}
		ids[i] = tab.Style(cell.Style{Fg: top, Bg: bot})
	}
	black := func(mx, my int) bool {
		x, y := mx/k-quiet, my/k-quiet
		return x >= 0 && y >= 0 && x < q.code.Size && y < q.code.Size && q.code.Black(x, y)
	}
	noColor := f.Depth() == token.NoColor
	clip := at.Intersect(f.ClipRect())
	for cy := range h {
		if y := at.Y + cy; y < clip.Y || y >= clip.Y+clip.H {
			continue
		}
		for cx := range w {
			if x := at.X + cx; x < clip.X || x >= clip.X+clip.W {
				continue
			}
			i := 0
			if black(cx, cy*2) {
				i |= 1
			}
			if cy*2+1 < n && black(cx, cy*2+1) {
				i |= 2
			}
			if noColor {
				f.Buf.Set(at.X+cx, at.Y+cy, tab.TextCell(qrBlocks[i], 1, 0))
				continue
			}
			f.Buf.Set(at.X+cx, at.Y+cy, tab.TextCell("▀", 1, ids[i]))
		}
	}
}

var qrBlocks = [4]string{"█", "▄", "▀", " "}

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
