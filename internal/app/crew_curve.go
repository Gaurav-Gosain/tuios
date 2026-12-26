package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const crewTones = 48

type crewPNGPool struct{ held *png.EncoderBuffer }

func (p *crewPNGPool) Get() *png.EncoderBuffer { return p.held }

func (p *crewPNGPool) Put(b *png.EncoderBuffer) { p.held = b }

type crewCurve struct {
	cells []string
	ink   color.Color
	from  uint64
	sum   uint64
	used  bool
}

type crewCurveID struct {
	host, agent      string
	crew             int
	cols, rows, step int
	cpu              bool
}

func (m *OS) crewCurvesOn() bool {
	pal := m.cockpitPalette()
	return m.Inbox.ck.spawn == nil && m.threadPlaceholders() && theme.ColorProfile() == colorprofile.TrueColor &&
		pal.Depth != chromekit.Depth16 && pal.Depth != chromekit.Depth256
}

func (m *OS) crewCurveCell() image.Point {
	if !m.Inbox.ck.mp.on || !m.crewCurvesOn() {
		return image.Point{}
	}
	w, h := m.hostCellSize()
	return image.Pt(w, h)
}

func (k crewCurveID) key() previewKey {
	h := sha256.New()
	h.Write([]byte("crew\x00" + k.host + "\x00" + k.agent + "\x00"))
	cpu := 0
	if k.cpu {
		cpu = 1
	}
	_ = binary.Write(h, binary.LittleEndian, [...]int64{int64(k.crew), int64(k.cols), int64(k.rows), int64(k.step), int64(cpu)})
	out := previewKey{cols: k.cols, rows: k.rows, mode: composer.PreviewPixels}
	h.Sum(out.sum[:0])
	return out
}

func (p *crewPen) curve(x, y, w, h int, ids []int, n int, cpu bool, vals []float64, full float64, ink color.Color) bool {
	if p.cell.X <= 0 || p.cell.Y <= 0 || len(ids) == 0 || w > placeholderMaxCells || y < 0 || y+h > p.h {
		return false
	}
	first := &p.mod.nodes[ids[0]]
	key := crewCurveID{host: first.e.Host, agent: first.key, crew: len(ids), cols: w, rows: h, step: n, cpu: cpu}.key()
	mp := &p.m.Inbox.ck.mp
	if mp.curves == nil {
		mp.curves = map[previewKey]*crewCurve{}
	}
	pv := p.m.replyPreviewer()
	cv := mp.curves[key]
	if cv == nil {
		id := pv.placeholderID(key)
		cv = &crewCurve{cells: make([]string, w*h), ink: color.RGBA{uint8(id >> 16), uint8(id >> 8), uint8(id), 0xff}}
		for i := range cv.cells {
			cv.cells[i] = string([]rune{kitty.Placeholder, kitty.Diacritic(i / w), kitty.Diacritic(i % w), kitty.Diacritic(int(id >> 24))})
		}
		mp.curves[key] = cv
	}
	cv.used = true
	size := image.Pt(w*p.cell.X, h*p.cell.Y)
	if from := crewCurveSum(size, vals, 1/full, ink); from != cv.from {
		line := max(float64(p.cell.Y)/12, 1)
		ys := crewHeights(size, line, vals, full)
		if sum := crewCurveSum(size, ys, 0, ink); sum != cv.sum {
			pic := crewCurvePNG(&p.png, size, line, ys, ink)
			if pic == nil {
				return false
			}
			cv.sum = sum
			pv.replace(key, &previewPicture{png: pic, w: size.X, h: size.Y})
		}
		cv.from = from
	}
	for i, text := range cv.cells {
		if p.c.cluster(x+i%w, y+i/w, text, cv.ink) {
			p.cells[(y+i/w)*p.w+x+i%w].lock = true
		}
	}
	return true
}

func (p *crewPen) dropCurves() {
	mp := &p.m.Inbox.ck.mp
	for k, cv := range mp.curves {
		if !cv.used {
			delete(mp.curves, k)
			p.m.replyPreviewer().retire(k)
		}
	}
}

func (m *OS) crewCurvePlacements(want []previewPlacement) []previewPlacement {
	mp := &m.Inbox.ck.mp
	if !m.ShowInbox || !mp.on || m.Inbox.ck.img != nil || !m.crewCurvesOn() {
		return want
	}
	for k := range mp.curves {
		want = append(want, previewPlacement{key: k, cols: k.cols, rows: k.rows, virtual: true})
	}
	return want
}

func (p *replyPreview) replace(k previewKey, pic *previewPicture) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pics[k] = pic
	if ph := p.ph[k]; ph != nil {
		ph.stale, ph.dead = true, false
	}
}

func (p *replyPreview) retire(k previewKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ph := p.ph[k]; ph != nil {
		ph.dead = true
	}
}

func crewCurveSum(size image.Point, vals []float64, share float64, ink color.Color) uint64 {
	h := uint64(14695981039346656037)
	add := func(v uint64) {
		h = (h ^ v) * 1099511628211
		h ^= h >> 29
	}
	r, g, b, _ := ink.RGBA()
	add(uint64(size.X)<<32 | uint64(size.Y))
	add(uint64(r)<<32 | uint64(g)<<16 | uint64(b))
	add(math.Float64bits(share))
	for _, v := range vals {
		if share == 0 {
			v = math.Round(v * 4)
		}
		add(math.Float64bits(v))
	}
	return h | 1
}

func crewHeights(size image.Point, line float64, vals []float64, full float64) []float64 {
	n := len(vals)
	ys := make([]float64, size.X)
	for i := range ys {
		ys[i] = -1
	}
	if n == 0 || full <= 0 {
		return ys
	}
	step := float64(size.X) / float64(n)
	at := func(i int) float64 {
		return float64(size.Y) - line/2 - min(vals[i]/full, 1)*(float64(size.Y)-line)
	}
	for a := 0; a < n; a++ {
		if vals[a] < 0 {
			continue
		}
		b := a
		for b+1 < n && vals[b+1] >= 0 {
			b++
		}
		slope := make([]float64, b-a+1)
		for i := a + 1; i < b; i++ {
			l, r := at(i)-at(i-1), at(i+1)-at(i)
			if l*r > 0 {
				slope[i-a] = 2 * l * r / (l + r)
			}
		}
		for x := int(math.Round(float64(a) * step)); x < min(int(math.Round(float64(b+1)*step)), size.X); x++ {
			t := (float64(x)+0.5)/step - 0.5
			i := min(max(int(math.Floor(t)), a), b)
			f := min(max(t-float64(i), 0), 1)
			if i == b || f == 0 {
				ys[x] = at(i)
				continue
			}
			f2, f3 := f*f, f*f*f
			ys[x] = (2*f3-3*f2+1)*at(i) + (f3-2*f2+f)*slope[i-a] + (3*f2-2*f3)*at(i+1) + (f3-f2)*slope[i+1-a]
		}
		a = b
	}
	return ys
}

func crewCurvePNG(pool *crewPNGPool, size image.Point, line float64, ys []float64, ink color.Color) []byte {
	c := color.NRGBAModel.Convert(ink).(color.NRGBA)
	pal := make(color.Palette, crewTones+1)
	for i := range pal {
		pal[i] = color.NRGBA{c.R, c.G, c.B, uint8(i * 255 / crewTones)}
	}
	img := image.NewPaletted(image.Rectangle{Max: size}, pal)
	bottom := float64(size.Y)
	for x, y := range ys {
		if y < 0 {
			continue
		}
		lean := 0.0
		if x > 0 && x+1 < len(ys) && ys[x-1] >= 0 && ys[x+1] >= 0 {
			lean = (ys[x+1] - ys[x-1]) / 2
		}
		lean = math.Sqrt(1 + lean*lean)
		on := min(0.45+(bottom-line/2-y)/2, 1)
		for py := max(int(y-line*lean)-1, 0); py < size.Y; py++ {
			mid := float64(py) + 0.5
			tone := on * min(max(line/2+0.5-math.Abs(mid-y)/lean, 0), 1)
			if mid > y {
				tone = max(tone, 0.42-0.34*(mid-y)/max(bottom-y, 1))
			}
			img.Pix[py*img.Stride+x] = uint8(tone*crewTones + 0.5)
		}
	}
	var b bytes.Buffer
	enc := png.Encoder{BufferPool: pool}
	if enc.Encode(&b, img) != nil {
		return nil
	}
	return b.Bytes()
}
