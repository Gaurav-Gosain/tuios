package phone

import (
	"bytes"
	"errors"
	"mime"
	"net/http"
	"path"
	"strconv"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/page"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	// bigSide is the most pixels on a side of a picture that fills the window:
	// enough to read the text of a screenshot.
	bigSide = 3072
	// pullsShut is how far a finger pulls a picture down to close it.
	pullsShut = 110
	// throws is the least speed that goes to the next picture or closes one.
	throws = 500
	// tapsApart is the most time between the two touches of a double touch.
	tapsApart = 300 * time.Millisecond
	// shutTime is the way of a picture back to its place.
	shutTime = 220 * time.Millisecond
)

var shutMove = ui.Animation{Duration: shutTime, Ease: ui.EaseOut}

// bigPicture is a picture that can fill the window.
type bigPicture struct {
	id, name string
	// machine is where read reads it, and is empty for a picture of this device.
	machine string
	read    func() ([]byte, error)
	// small shows until the whole picture is here.
	small         func() *ui.Bitmap
	width, height float32
}

// bigPictures are the pictures that a swipe goes through, and the first of them
// to show.
type bigPictures struct {
	list []bigPicture
	at   int
}

// bigShown is what the app has of a picture that fills the window.
type bigShown struct {
	data    []byte
	picture page.Picture
	busy    bool
	err     error
}

func (b *bigShown) here() bool { return b != nil && b.picture.Has() }

// bigState is the open viewer.
type bigState struct {
	a     *App
	list  []bigPicture
	at    *ui.Signal[int]
	open  *ui.Signal[bool]
	got   map[string]*bigShown
	ver   *ui.Signal[int]
	zoom  *zoomer
	stage ui.Element
	// grown goes from 0, where the picture has its place on the page, to 1. slide
	// and pull are how far a finger moved it aside and down.
	grown, slide, pull *ui.Animated
	shutting, gone     bool
	hold               grip
}

type grip struct {
	on    bool
	axis  s.Axis
	taken bool
	// tap says that the finger did not move since began.
	tap        bool
	began      time.Time
	from, last ui.Point
	speed      speed
}

// inPlace marks el as the place of a picture on a page: from there it grows, and
// there it goes back. While it is large, its place is empty.
func (a *App) inPlace(id string, el ui.Element) ui.Element {
	a.bigFrom[id] = el
	ui.OnCleanup(func() {
		if a.bigFrom[id] == el {
			delete(a.bigFrom, id)
		}
	})
	return el.Style(s.Opacity(func() float32 {
		if a.bigNow.Get() == id {
			return 0
		}
		return 1
	}))
}

// showPicture fills the window with the picture that has the id.
func (a *App) showPicture(list []bigPicture, id string) {
	for i, p := range list {
		if p.id == id {
			a.big.Set(&bigPictures{list, i})
			return
		}
	}
}

func (a *App) bigPicturePart() {
	open := ui.NewSignal(false)
	ui.Watch(func() bool { return a.big.Get() != nil }, func(on, _ bool) { open.Set(on) })
	ui.DialogBase(open, func(back, panel ui.Element) {
		p := a.big.Peek()
		if p == nil {
			return
		}
		back.Style(s.Background(s.Transparent), s.Align(s.Stretch), s.Justify(s.Start))
		panel.Label("Picture").Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip))
		v := &bigState{a: a, list: p.list, at: ui.NewSignal(p.at), open: open, got: map[string]*bigShown{}, ver: ui.NewSignal(0),
			grown: ui.NewAnimated(0, sheetSpring), slide: ui.NewAnimated(0, sheetSpring), pull: ui.NewAnimated(0, sheetSpring)}
		a.viewer = v
		ui.OnCleanup(v.end)
		v.view()
	})
}

func (v *bigState) now() *bigPicture { return &v.list[v.at.Get()] }

func (v *bigState) shown(id string) *bigShown { v.ver.Get(); return v.got[id] }

func (v *bigState) end() {
	v.gone, v.a.viewer = true, nil
	for _, g := range v.got {
		g.picture.Close()
	}
	v.a.big.Set(nil)
	v.a.bigNow.Set("")
}

// shut moves the picture back to its place and closes the viewer.
func (v *bigState) shut() {
	if v.shutting {
		return
	}
	v.shutting = true
	v.zoom.whole()
	v.slide.Set(0)
	v.grown.Animate(0, shutMove)
	v.pull.Animate(0, shutMove)
	ui.Current().After(shutTime, func() {
		if !v.gone {
			v.open.Set(false)
		}
	})
}

func (v *bigState) load() {
	p := v.list[v.at.Peek()]
	for id, g := range v.got {
		if id != p.id && !g.busy {
			g.picture.Close()
			delete(v.got, id)
		}
	}
	if g := v.got[p.id]; g != nil && (g.busy || g.here()) {
		return
	}
	g := &bigShown{busy: true}
	v.got[p.id] = g
	v.ver.Update(func(n int) int { return n + 1 })
	read := func() (bigShown, error) {
		data, err := p.read()
		if err != nil {
			return bigShown{}, err
		}
		out := bigShown{data: data}
		out.picture, out.err = bigOf(data)
		return out, nil
	}
	done := func(out bigShown, err error) {
		if v.gone {
			out.picture.Close()
			return
		}
		if err != nil {
			out.err = err
		}
		*g = out
		v.ver.Update(func(n int) int { return n + 1 })
	}
	if p.machine != "" {
		fetch(v.a, p.machine, read, done)
		return
	}
	go func() {
		out, err := read()
		v.a.later(func() { done(out, err) })
	}()
}

func (v *bigState) again() {
	delete(v.got, v.list[v.at.Peek()].id)
	v.load()
}

func bigOf(data []byte) (page.Picture, error) {
	if bytes.HasPrefix(data, []byte("GIF8")) {
		return page.Decode(data)
	}
	bm, err := ui.DecodeBitmapScaled(data, bigSide)
	if err != nil {
		return page.Decode(data)
	}
	w, h := bm.Size()
	return page.Picture{Still: bm, Width: float32(w), Height: float32(h)}, nil
}

// pictureGone reports whether the machine answered that it has no such picture.
func pictureGone(err error) bool {
	var said *dc.VerbCallError
	return errors.As(err, &said) && (said.Code == session.ErrVerbInvalidParams || said.Code == session.ErrVerbNoTranscript)
}

// sizeOf is the size of the picture in its room, before a finger zooms it.
func (v *bigState) sizeOf(p *bigPicture, room ui.Size) ui.Size {
	w, h := p.width, p.height
	if g := v.shown(p.id); g.here() {
		w, h = g.picture.Width, g.picture.Height
	} else if bm := p.small(); bm != nil {
		bw, bh := bm.Size()
		w, h = float32(bw), float32(bh)
	}
	if w <= 0 || h <= 0 {
		w, h = 3, 2
		return pictureIn(w*100, h*100, room)
	}
	return pictureIn(w, h, room)
}

// pose is where the picture i stands now.
func (v *bigState) pose(i int, p *bigPicture) s.Attr {
	room := v.stage.Size()
	return s.Dynamic(func() s.Attr {
		in, size := room.Get(), v.sizeOf(p, room.Get())
		at := s.Of(s.Width(size.Width), s.Height(size.Height), s.Left((in.Width-size.Width)/2), s.Top((in.Height-size.Height)/2))
		aside := float32(i-v.at.Get())*(in.Width+bigGap) + v.slide.Get()
		if i != v.at.Get() {
			return s.Of(at, s.Translate(aside, 0), s.Opacity(min(1, v.grown.Get())))
		}
		g, down := v.grown.Get(), v.pull.Get()
		k, x, y := 1-0.25*min(1, max(0, down)/max(1, in.Height)), aside, down
		light, round := float32(1), float32(0)
		if from, ok := v.place(p.id); ok && size.Width > 0 {
			k *= g + (1-g)*from.W/size.Width
			round = max(0, 1-g) * bigRound / k
			mid := v.stage.Bounds()
			x += (1 - g) * (from.X + from.W/2 - mid.X - mid.W/2)
			y += (1 - g) * (from.Y + from.H/2 - mid.Y - mid.H/2)
		} else {
			k *= 0.9 + 0.1*g
			light = max(0, min(1, g))
		}
		z := v.zoom
		return s.Of(at, s.Translate(x+z.x.Get(), y+z.y.Get()), s.Scale(k*z.k.Get()), s.Opacity(light), s.Radius(round), s.Overflow(s.Clip))
	})
}

const (
	// bigGap is the room between two pictures.
	bigGap = 24
	// bigRound is the corner of a picture on a page.
	bigRound = 14
)

// place is where the picture stands on the page under the viewer.
func (v *bigState) place(id string) (ui.Rect, bool) {
	el, ok := v.a.bigFrom[id]
	if !ok {
		return ui.Rect{}, false
	}
	b, win := ui.Untrack(el.Bounds), ui.Current().Size().Peek()
	return b, b.W > 0 && b.H > 0 && b.Y < win.Height && b.Y+b.H > 0
}

func (v *bigState) view() {
	a, safe, win := v.a, ui.Current().SafeArea(), ui.Current().Size()
	all := s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
	bars := func() float32 {
		return max(0, min(1, v.grown.Get()*2.5-1.5)*(1-6*max(0, v.pull.Get())/max(1, win.Get().Height)))
	}
	ui.Shortcut(0, ui.KeyBack, v.shut)
	ui.Shortcut(0, ui.KeyLeft, func() { v.turn(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { v.turn(1) })
	ui.Watch(v.open.Get, func(on, _ bool) {
		if !on && !v.shutting {
			v.open.Set(true)
			v.shut()
		}
	})
	ui.Box().Style(all, s.Background(tone.Ground), s.Opacity(func() float32 {
		return max(0, min(1, v.grown.Get()*1.6)*(1-0.8*min(1, max(0, v.pull.Get())/max(1, win.Get().Height*0.6))))
	}))
	high, low := ui.NewSignal(float32(0)), ui.NewSignal(float32(0))
	v.stage = ui.Box().Style(s.Position(s.Absolute), s.Left(func() float32 { return safe.Get().Left }), s.Right(func() float32 { return safe.Get().Right }), s.Top(high.Get), s.Bottom(low.Get))
	v.zoom = newZoomer(func() ui.Rect { return ui.Untrack(v.stage.Bounds) }, func() ui.Size {
		in := ui.Untrack(v.stage.Bounds)
		return ui.Untrack(func() ui.Size { return v.sizeOf(v.now(), ui.Size{Width: in.W, Height: in.H}) })
	})
	v.fingers()
	v.stage.Children(v.pictures)
	head := row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Gap(8), s.Background(tone.Ground), s.Opacity(bars),
		s.Padding(func() s.Edges {
			in := safe.Get()
			return s.Edges{Top: in.Top + 4, Right: in.Right + 8, Bottom: 4, Left: in.Left + margin}
		})).Children(func() {
		line(func() string { return v.now().name }, font.Name, tone.Text).Role(ui.RoleHeading).Style(s.Grow(1), s.Basis(0))
		iconButton("x", "Close", v.shut)
	})
	foot := row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Gap(8), s.Wrap(true), s.Justify(s.Center), s.Background(tone.Ground), s.Opacity(bars),
		s.Padding(func() s.Edges {
			in := safe.Get()
			return s.Edges{Top: 8, Right: in.Right + margin, Bottom: in.Bottom + 12, Left: in.Left + margin}
		})).Children(v.deeds)
	tall := func(el ui.Element, to *ui.Signal[float32]) {
		size := el.Size()
		ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { to.Set(h) })
		afterFrame(func() { to.Set(size.Peek().Height) })
	}
	tall(head, high)
	tall(foot, low)
	ui.Watch(func() string { return v.now().id }, func(id, _ string) {
		a.bigNow.Set(id)
		v.load()
	})
	afterFrame(func() {
		a.bigNow.Set(v.list[v.at.Peek()].id)
		v.load()
		v.grown.Set(1)
	})
	if m := v.list[v.at.Peek()].machine; m != "" {
		a.eachLink(m, v.load)
	}
}

func (v *bigState) words(i int) string {
	if len(v.list) > 1 {
		return v.list[i].name + ", " + v.count(i)
	}
	return v.list[i].name
}

func (v *bigState) count(i int) string {
	return strconv.Itoa(i+1) + " of " + strconv.Itoa(len(v.list))
}

func (v *bigState) pictures() {
	near := ui.NewMemoFunc(func() []int {
		var out []int
		for i := max(0, v.at.Get()-1); i <= min(len(v.list)-1, v.at.Get()+1); i++ {
			out = append(out, i)
		}
		return out
	}, func(x, y []int) bool { return len(x) == len(y) && x[0] == y[0] })
	ui.For(near, func(i int) int { return i }, func(i int) {
		p := &v.list[i]
		ui.Box().Style(s.Position(s.Absolute), v.pose(i, p)).PassThrough(true).Role(ui.RoleImage).Label(v.words(i)).Children(func() {
			ui.DynamicOn(func() bool { return v.shown(p.id).here() }, func(whole bool) {
				full := s.Of(s.Width(s.Fill), s.Height(s.Fill))
				if whole {
					v.got[p.id].picture.View().Fit(ui.Contain).Style(full)
					return
				}
				ui.DynamicOn(p.small, func(bm *ui.Bitmap) {
					if bm != nil {
						ui.Image(bm).Fit(ui.Contain).Style(full)
					}
				})
			})
		})
	})
	ui.Show(func() bool { p := v.now(); return p.small() == nil && !v.shown(p.id).here() }, v.empty)
}

// empty says why there is no picture yet.
func (v *bigState) empty() {
	column(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Padding(24), s.Gap(16), s.Align(s.Center), s.Justify(s.Center), s.Opacity(func() float32 { return max(0, min(1, v.grown.Get())) })).Children(func() {
		ui.DynamicOn(func() error {
			if g := v.shown(v.now().id); g != nil {
				return g.err
			}
			return nil
		}, func(err error) {
			say := func(text string) { txt(text, font.Body, tone.Text2).Role(ui.RoleStatus).Style(s.TextAlign(s.Center)) }
			p := v.list[v.at.Peek()]
			g := v.got[p.id]
			switch {
			case err == nil:
				ring(24, tone.Text2)
				say("Loading the picture")
			case pictureGone(err):
				say("This picture is gone. " + p.machine + " does not have it anymore.")
			case g != nil && len(g.data) > 0:
				say("This device cannot show this picture. You can save it or share it.")
			default:
				say("The picture did not load.")
				button("Try again", lookPlain, v.again)
			}
		})
	})
}

func (v *bigState) deeds() { ui.DynamicOn(func() bool { return v.a.scale() >= hugeText }, v.deedsAt) }

func (v *bigState) deedsAt(huge bool) {
	ui.Show(func() bool {
		p := v.now()
		g := v.shown(p.id)
		return p.small() != nil && g != nil && g.err != nil
	}, func() {
		row(s.Width(s.Fill), s.Gap(8), s.Justify(s.Center), s.Wrap(true)).Children(func() {
			txt("This is a small copy. The whole picture did not load.", font.Line, tone.Text2).Role(ui.RoleStatus).Style(s.TextAlign(s.Center), s.MaxWidth(s.Percent(100)))
			button("Try again", lookQuiet, v.again)
		})
	})
	if huge {
		v.steps(true)
	}
	h := v.a.Hooks
	none := func() bool { g := v.shown(v.now().id); return g == nil || len(g.data) == 0 }
	if h.SharePicture != nil {
		button("Share", lookPlain, func() {
			v.give(func(name string, data []byte) error { return h.SharePicture(name, data) }, "The app could not share the picture. Try again.")
		}).Disabled(none)
	}
	if !huge {
		v.steps(false)
	}
	if h.SavePicture != nil {
		button("Save", lookPlain, func() {
			v.give(func(name string, data []byte) error {
				saved, err := h.SavePicture(name, data)
				if saved && err == nil {
					v.a.Toast("The picture is saved.")
				}
				return err
			}, "The app could not save the picture. Try again.")
		}).Disabled(none)
	}
}

// steps go to the picture before and to the next one. alone gives them a line.
func (v *bigState) steps(alone bool) {
	if len(v.list) < 2 {
		return
	}
	wide := s.Of()
	if alone {
		wide = s.Width(s.Fill)
	}
	row(s.Gap(0), s.Grow(1), s.Justify(s.Center), wide).Children(func() {
		iconButton("chevron-left", "The picture before", func() { v.turn(-1) }).Disabled(func() bool { return v.at.Get() == 0 })
		txt(func() string { return v.count(v.at.Get()) }, font.Line, tone.Text2).Style(tabular, s.NoShrink(true))
		iconButton("chevron-right", "The next picture", func() { v.turn(1) }).Disabled(func() bool { return v.at.Get() == len(v.list)-1 })
	})
}

func (v *bigState) give(to func(name string, data []byte) error, sorry string) {
	p := v.list[v.at.Peek()]
	g := v.got[p.id]
	if g == nil || len(g.data) == 0 {
		return
	}
	name, data := fileNameOf(p.name, g.data), g.data
	go func() {
		if to(name, data) != nil {
			v.a.Toast(sorry)
		}
	}()
}

// fileNameOf is the name of a picture as a file, with the end that its data has.
func fileNameOf(name string, data []byte) string {
	if path.Ext(name) != "" {
		return name
	}
	kind := http.DetectContentType(data)
	switch kind {
	case "image/png":
		return name + ".png"
	case "image/jpeg":
		return name + ".jpg"
	}
	if list, err := mime.ExtensionsByType(kind); err == nil && len(list) > 0 {
		return name + list[0]
	}
	return name
}

func (v *bigState) turn(by int) {
	to := v.at.Peek() + by
	if v.shutting || to < 0 || to >= len(v.list) {
		v.slide.Set(0)
		return
	}
	v.zoom.k.Jump(1)
	v.zoom.x.Jump(0)
	v.zoom.y.Jump(0)
	v.slide.Jump(v.slide.Peek() + float32(by)*(ui.Untrack(v.stage.Bounds).W+bigGap))
	v.at.Set(to)
	v.slide.Set(0)
}

func (v *bigState) fingers() {
	c := ui.Current()
	v.stage.OnPinch(func(p ui.Pinch) {
		if v.shutting {
			return
		}
		v.hold.on = false
		v.slide.Set(0)
		v.pull.Set(0)
		v.zoom.pinch(p)
	})
	v.stage.OnPointer(func(ev ui.PointerEvent) {
		h := &v.hold
		if v.shutting || ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			again := ev.Clicks == 2 || h.tap && c.Now().Sub(h.began) < tapsApart && max(abs32(ev.Window.X-h.from.X), abs32(ev.Window.Y-h.from.Y)) < 40
			*h = grip{on: true, tap: !again, began: c.Now(), from: ev.Window, last: ev.Window, speed: speed{at: c.Now()}}
			if again {
				h.on = false
				v.zoom.double(ui.Point{X: ev.X, Y: ev.Y})
			}
		case ui.PointerMove:
			if h.on {
				v.drags(ev.Window, c.Now())
			}
		case ui.PointerRelease, ui.PointerCancel:
			if h.on {
				h.on = false
				v.lets(ev.Kind == ui.PointerRelease)
			}
		}
	})
}

func (v *bigState) drags(to ui.Point, now time.Time) {
	h := &v.hold
	dx, dy := to.X-h.last.X, to.Y-h.last.Y
	h.last = to
	if max(abs32(to.X-h.from.X), abs32(to.Y-h.from.Y)) > 8 {
		h.tap = false
	}
	h.speed.moved(dx, dy, now)
	if v.zoom.large() {
		v.zoom.pan(dx, dy)
		return
	}
	if !h.taken {
		ax, ay := abs32(to.X-h.from.X), abs32(to.Y-h.from.Y)
		if max(ax, ay) < 8 {
			return
		}
		h.taken, h.axis = true, s.Vertical
		if ax > ay {
			h.axis = s.Horizontal
		}
		return
	}
	if h.axis == s.Vertical {
		v.pull.Jump(max(-24, v.pull.Peek()+dy))
		return
	}
	at := v.slide.Peek() + dx
	if at > 0 && v.at.Peek() == 0 || at < 0 && v.at.Peek() == len(v.list)-1 {
		at = v.slide.Peek() + dx/3
	}
	v.slide.Jump(at)
}

func (v *bigState) lets(thrown bool) {
	h := &v.hold
	if !h.taken || v.zoom.large() {
		return
	}
	if h.axis == s.Vertical {
		if thrown && (v.pull.Peek() > pullsShut || v.pull.Peek() > 24 && h.speed.y > throws) {
			v.shut()
			return
		}
		v.pull.Set(0)
		return
	}
	at, wide := v.slide.Peek(), ui.Untrack(v.stage.Bounds).W
	switch {
	case thrown && (at < -wide/3 || at < -16 && h.speed.x < -throws):
		v.turn(1)
	case thrown && (at > wide/3 || at > 16 && h.speed.x > throws):
		v.turn(-1)
	default:
		v.slide.Set(0)
	}
}
