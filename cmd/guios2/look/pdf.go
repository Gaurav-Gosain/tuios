package look

import (
	"context"
	"math"
	"slices"
	"sort"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

const (
	pagePad   = 16
	pageGap   = 12
	pageAsks  = 2
	pagesKept = 8
	pageDev   = 2
)

type pdfView struct {
	ready   *ui.Signal[bool]
	err     *ui.Signal[string]
	zoom    *ui.Signal[float32]
	pageNo  *ui.Signal[int]
	pct     *ui.Signal[int]
	fitPage *ui.Signal[bool]
	doc     preview.Doc
	sizes   [][2]float64
	tops    []float64
	widest  float64
	tallest float64

	c     *ui.Context
	ctx   context.Context
	st    *ui.ScrollState
	box   ui.Element
	size  ui.Reader[ui.Size]
	scale ui.Reader[float32]
	shown ui.Reader[[2]int]
	page  ui.Reader[int]
	pics  map[int]*pagePic
	asks  map[int]*pageAsk
}

type pagePic struct {
	src *ui.Signal[ui.ImageSource]
	px  int
}

type pageAsk struct {
	px     int
	cancel context.CancelFunc
}

func (pd *pdfView) close() {
	if pd.doc != nil {
		pd.doc.Close()
	}
}

func (l *Look) pdf() *pdfView {
	if l.pd != nil {
		return l.pd
	}
	pd := &pdfView{ready: ui.NewSignal(false), err: ui.NewSignal(""), zoom: ui.NewSignal[float32](1), pageNo: ui.NewSignal(0), pct: ui.NewSignal(0), fitPage: ui.NewSignal(false),
		pics: map[int]*pagePic{}, asks: map[int]*pageAsk{}}
	l.pd = pd
	c, ctx, path := ui.Current(), l.ctx, l.Path
	pd.c, pd.ctx = c, ctx
	go func() {
		doc, err := preview.OpenPDF(ctx, path)
		var sizes [][2]float64
		if err == nil {
			sizes = make([][2]float64, doc.Pages())
			for i := range sizes {
				w, h := doc.PageSize(i)
				if w <= 0 || h <= 0 {
					w, h = 612, 792
				}
				sizes[i] = [2]float64{w, h}
			}
		}
		c.Post(func() {
			if ctx.Err() != nil {
				if doc != nil {
					doc.Close()
				}
				return
			}
			if err != nil {
				pd.err.Set(pdfText(err))
				return
			}
			if len(sizes) == 0 {
				doc.Close()
				pd.err.Set("The PDF has no pages.")
				return
			}
			pd.doc, pd.sizes = doc, sizes
			pd.tops = make([]float64, len(sizes)+1)
			for i, sz := range sizes {
				pd.tops[i+1] = pd.tops[i] + sz[1]
				pd.widest = max(pd.widest, sz[0])
				if i < 200 {
					pd.tallest = max(pd.tallest, sz[1])
				}
			}
			pd.ready.Set(true)
		})
	}()
	return pd
}

func pdfText(err error) string {
	if nt, ok := err.(preview.ErrNoTool); ok {
		return "Install " + string(nt) + " to show PDF files."
	}
	return ErrText(err)
}

func (pd *pdfView) top(i int, sc float32) float32 {
	return pagePad + float32(pd.tops[i])*sc + float32(i)*pageGap
}

func (pd *pdfView) at(y, sc float32) int {
	n := len(pd.sizes)
	i := sort.Search(n, func(i int) bool { return pd.top(i+1, sc) > y })
	return min(max(i, 0), n-1)
}

func (l *Look) pdfBody() {
	pd := l.pdf()
	ui.DynamicOn(func() [2]any { return [2]any{pd.ready.Get(), pd.err.Get()} }, func(k [2]any) {
		switch {
		case k[1].(string) != "":
			Failed(k[1].(string))
		case !k[0].(bool):
			waiting(l.Name)
		default:
			pd.view()
		}
	})
}

func (pd *pdfView) view() {
	pd.st = ui.NewScrollState()
	pd.box = ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.ScrollBoth), s.Background(theme.Base))
	pd.size = pd.box.Size()
	pd.scale = ui.NewMemo(func() float32 {
		w := pd.size.Get().Width
		if w <= 0 {
			return 1
		}
		sc := (w - 2*pagePad) / float32(pd.widest)
		if h := pd.size.Get().Height; pd.fitPage.Get() && h > 0 {
			sc = min(sc, (h-2*pagePad)/float32(pd.tallest))
		}
		return max(sc*pd.zoom.Get(), 0.05)
	})
	pd.shown = ui.NewMemo(func() [2]int {
		sc, y, h := pd.scale.Get(), pd.st.Y(), pd.size.Get().Height
		return [2]int{pd.at(max(y-h/2, 0), sc), pd.at(y+h*3/2, sc)}
	})
	pd.page = ui.NewMemo(func() int {
		return pd.at(pd.st.Y()+pd.size.Get().Height/3, pd.scale.Get())
	})
	list := ui.NewMemoFunc(func() []int {
		r := pd.shown.Get()
		out := make([]int, 0, r[1]-r[0]+1)
		for i := r[0]; i <= r[1]; i++ {
			out = append(out, i)
		}
		return out
	}, slices.Equal[[]int])
	width := func() float32 {
		return max(pd.size.Get().Width, float32(pd.widest)*pd.scale.Get()+2*pagePad)
	}
	pd.box.Label("Pages").TrackScroll(pd.st).OnScroll(func(e ui.ScrollEvent) bool {
		if e.Mods&(ui.Ctrl|ui.Super) == 0 {
			return false
		}
		k := float32(1.15)
		if e.DY > 0 {
			k = 1 / 1.15
		}
		pd.zoomBy(k)
		return true
	}).OnPinch(func(p ui.Pinch) { pd.zoomBy(p.Scale) }).Children(func() {
		ui.Box().Style(s.NoShrink(true),
			s.Width(func() s.Length { return s.Px(width()) }),
			s.Height(func() s.Length {
				return s.Px(pd.top(len(pd.sizes), pd.scale.Get()) - pageGap + pagePad)
			}),
		).Children(func() {
			ui.For(list, func(i int) int { return i }, func(i int) { pd.pageBox(i, width) })
		})
	})
	ui.Watch(func() [3]float32 {
		r := pd.shown.Get()
		return [3]float32{float32(r[0]), float32(r[1]), pd.scale.Get()}
	}, func(k, _ [3]float32) { pd.want(int(k[0]), int(k[1]), k[2]) })
	pd.bar()
	ui.Watch(pd.page.Get, func(v, _ int) { pd.pageNo.Set(v) })
	ui.Watch(func() int { return int(pd.scale.Get()*100 + 0.5) }, func(v, _ int) { pd.pct.Set(v) })
	ui.OnCleanup(func() {
		for i, a := range pd.asks {
			a.cancel()
			delete(pd.asks, i)
		}
	})
}

func (pd *pdfView) pic(i int) *pagePic {
	p := pd.pics[i]
	if p == nil {
		p = &pagePic{src: ui.NewSignal[ui.ImageSource](nil)}
		pd.pics[i] = p
	}
	return p
}

func (pd *pdfView) pageBox(i int, width func() float32) {
	w := func() float32 { return float32(pd.sizes[i][0]) * pd.scale.Get() }
	p := pd.pic(i)
	ui.Box().Style(s.Position(s.Absolute),
		s.Left(func() float32 { return (width() - w()) / 2 }),
		s.Top(func() float32 { return pd.top(i, pd.scale.Get()) }),
		s.Width(func() s.Length { return s.Px(w()) }),
		s.Height(func() s.Length { return s.Px(float32(pd.sizes[i][1]) * pd.scale.Get()) }),
		s.Background(s.RGB(255, 255, 255)), s.Radius(2), s.BorderWidth(1), s.BorderColor(theme.Line2),
	).Label("Page " + strconv.Itoa(i+1)).Children(func() {
		ui.Show(func() bool { return p.src.Get() == nil }, func() {
			ui.Text(strconv.Itoa(i+1)).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0),
				s.TextAlign(s.Center), s.Align(s.Center), s.Justify(s.Center), s.FontSize(13), s.TextColor(s.RGBA(0, 0, 0, 0.3)))
		})
		ui.Image(func() ui.ImageSource { return p.src.Get() }).Fit(ui.Contain).
			Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0))
	})
}

func (pd *pdfView) want(first, last int, sc float32) {
	px := func(i int) int {
		n := int(math.Ceil(float64(float32(pd.sizes[i][0])*sc*pageDev)/128)) * 128
		return min(max(n, 256), preview.MaxPagePx)
	}
	for i, a := range pd.asks {
		if i < first-1 || i > last+1 {
			a.cancel()
			delete(pd.asks, i)
		}
	}
	if len(pd.pics) > pagesKept {
		for i, p := range pd.pics {
			if i < first-2 || i > last+2 {
				p.src.Set(nil)
				delete(pd.pics, i)
			}
		}
	}
	mid := pd.page.Peek()
	order := make([]int, 0, last-first+1)
	for i := first; i <= last; i++ {
		order = append(order, i)
	}
	sort.Slice(order, func(x, y int) bool { return abs(order[x]-mid) < abs(order[y]-mid) })
	for _, i := range order {
		if len(pd.asks) >= pageAsks {
			return
		}
		n := px(i)
		if p := pd.pics[i]; p != nil && p.px >= n*7/8 {
			continue
		}
		if a := pd.asks[i]; a != nil {
			if a.px >= n*7/8 {
				continue
			}
			a.cancel()
		}
		pd.render(i, n)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (pd *pdfView) render(i, px int) {
	ctx, cancel := context.WithCancel(pd.ctx)
	a := &pageAsk{px: px, cancel: cancel}
	pd.asks[i] = a
	doc, c := pd.doc, pd.c
	go func() {
		img, err := doc.Render(ctx, i, px)
		var bm *ui.Bitmap
		if err == nil {
			bm = ui.NewBitmap(img)
		}
		c.Post(func() {
			if pd.asks[i] == a {
				delete(pd.asks, i)
				cancel()
			}
			if ctx.Err() != nil && err != nil || bm == nil {
				return
			}
			p := pd.pic(i)
			p.px = px
			p.src.Set(bm)
			if r := pd.shown.Peek(); len(pd.asks) < pageAsks {
				pd.want(r[0], r[1], pd.scale.Peek())
			}
		})
	}()
}

func (pd *pdfView) zoomBy(k float32) {
	if pd.box == (ui.Element{}) {
		return
	}
	old := pd.scale.Peek()
	if k == 0 {
		pd.zoom.Set(1)
	} else {
		pd.zoom.Set(min(max(pd.zoom.Peek()*k, 0.25), 8))
	}
	ns := pd.scale.Peek()
	h := pd.size.Peek().Height
	cy := pd.st.Y() + h/2
	i := pd.at(cy, old)
	within := (cy - pd.top(i, old)) / old
	cx := pd.st.X() + pd.size.Peek().Width/2
	pd.st.ScrollTo(max((cx-pagePad)*ns/old+pagePad-pd.size.Peek().Width/2, 0), max(pd.top(i, ns)+within*ns-h/2, 0))
}

func (pd *pdfView) goTo(i int) {
	if pd.box == (ui.Element{}) {
		return
	}
	i = min(max(i, 0), len(pd.sizes)-1)
	pd.st.ScrollTo(pd.st.X(), pd.top(i, pd.scale.Peek())-pagePad/2, ui.Smooth)
}

func (pd *pdfView) toggleFit() {
	if pd.box == (ui.Element{}) {
		return
	}
	i := pd.page.Peek()
	pd.fitPage.Set(!pd.fitPage.Peek())
	pd.zoom.Set(1)
	pd.st.ScrollTo(0, pd.top(i, pd.scale.Peek())-pagePad/2)
}

func (pd *pdfView) key(k ui.KeyEvent) bool {
	if !pd.ready.Peek() || pd.page == nil {
		return false
	}
	switch {
	case k.Key == ui.KeyEqual:
		pd.zoomBy(1.25)
	case k.Key == ui.KeyMinus:
		pd.zoomBy(0.8)
	case k.Key == ui.Key0:
		pd.zoomBy(0)
	case k.Key == ui.KeyZ:
		pd.toggleFit()
	case k.Key == ui.KeyN, k.Key == ui.KeyJ && k.Mods&ui.Shift != 0:
		pd.goTo(pd.page.Peek() + 1)
	case k.Key == ui.KeyP, k.Key == ui.KeyK && k.Mods&ui.Shift != 0:
		pd.goTo(pd.page.Peek() - 1)
	case k.Key == ui.KeyHome:
		pd.goTo(0)
	case k.Key == ui.KeyEnd:
		pd.goTo(len(pd.sizes) - 1)
	default:
		return false
	}
	return true
}

func (pd *pdfView) bar() {
	ui.Row().Style(s.Height(36), s.NoShrink(true), s.Padding(0, 10), s.Gap(4), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		glyph("↑", func() string { return "Previous page (p)" }, func() { pd.goTo(pd.pageNo.Peek() - 1) })
		glyph("↓", func() string { return "Next page (n)" }, func() { pd.goTo(pd.pageNo.Peek() + 1) })
		ui.Text(func() string {
			return "Page " + strconv.Itoa(pd.pageNo.Get()+1) + " of " + strconv.Itoa(len(pd.sizes))
		}).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.Padding(0, 6))
		ui.Box().Style(s.Grow(1))
		glyph("−", func() string { return "Zoom out (-)" }, func() { pd.zoomBy(0.8) })
		glyph(func() string { return strconv.Itoa(pd.pct.Get()) + "%" }, func() string { return "Fit the width (0)" }, func() { pd.zoomBy(0) })
		glyph("+", func() string { return "Zoom in (=)" }, func() { pd.zoomBy(1.25) })
		glyph(func() string {
			if pd.fitPage.Get() {
				return "Fit width"
			}
			return "Fit page"
		}, func() string { return "Fit the page or the width (z)" }, pd.toggleFit)
	})
}
