package tea

import (
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
)

const (
	kittyHeldPixels = 16 << 20
	kittyHeld       = 200
	kittyChunk      = 4096
	kittyRedraw     = 60 * time.Millisecond
	kittyReplies    = 400 * time.Millisecond
	kittyPoll       = 10 * time.Millisecond
	kittyIDSpace    = 0x550000
	kittyAnchor     = 0xffff
	kittyEnough     = 0.8
)

type kittyCopy struct {
	key string
	src image.Rectangle
	of  image.Point
}

type kittyPlace struct {
	at     cell.Rect
	copies [3]kittyCopy
}

type kittyShown struct {
	key  string
	id   uint32
	part uint32
	at   cell.Rect
	src  image.Rectangle
}

type kittyVersion struct {
	id   uint32
	size image.Point
	data []byte
	sent bool
}

type kittyImage struct {
	now, next *kittyVersion
	loading   bool
	failed    bool
	used      uint64
}

type kittyPic struct {
	img    image.Image
	of     image.Point
	scale  float64
	others bool
}

type kittyHost struct {
	mu     sync.Mutex
	on     bool
	done   bool
	base   uint32
	last   uint32
	seq    uint64
	images map[string]*kittyImage
	pics   map[string]kittyPic
	want   []kittyPlace
	shown  []kittyShown
	dead   []uint32

	wiped bool
	hold  time.Time
	round uint64
	asked map[uint32]bool
	lost  bool
	probe bool
	turn  bool
}

func (k *kittyHost) showing() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.want) > 0 || len(k.shown) > 0
}

func (k *kittyHost) turned() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.turn
}

func (k *kittyHost) redraw() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.images) == 0 {
		return
	}
	k.wiped, k.hold = true, time.Now().Add(kittyRedraw)
}

func (k *kittyHost) draw(want []kittyPlace, pics map[string]kittyPic) bt.Cmd {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.done || len(want) == 0 && len(k.want) == 0 {
		return nil
	}
	same := slices.Equal(want, k.want)
	k.want, k.pics = want, pics
	var cmds []bt.Cmd
	if len(want) > 0 {
		if k.images == nil {
			k.images = make(map[string]*kittyImage)
			k.base = uint32(1+rand.IntN(255))<<24 | kittyIDSpace
		}
		for _, p := range want {
			if cmd := k.load(p.copies[0].key); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
	}
	switch {
	case k.wiped && len(want) > 0:
		k.round++
		round, wait := k.round, max(time.Until(k.hold), 0)
		cmds = append(cmds, bt.Sequence(func() bt.Msg {
			time.Sleep(wait)
			return bt.RawMsg{Msg: k}
		}, func() bt.Msg { return k.recover(round) }))
	case !same:
		cmds = append(cmds, func() bt.Msg { return bt.RawMsg{Msg: k} })
	}
	switch len(cmds) {
	case 0:
		return nil
	case 1:
		return cmds[0]
	}
	return bt.Batch(cmds...)
}

func (k *kittyHost) load(key string) bt.Cmd {
	im, p := k.images[key], k.pics[key]
	if im == nil {
		im = &kittyImage{}
		k.images[key] = im
	}
	if im.loading || im.failed {
		return nil
	}
	have := im.next
	if have == nil {
		have = im.now
	}
	scale := p.scale
	if have != nil {
		if have.size == p.of || float64(have.size.X) >= float64(p.of.X)*scale*kittyEnough {
			return nil
		}
		scale *= 2
	} else if p.others {
		scale *= 2
	}
	im.loading, im.used = true, k.seq
	size := scaledSize(p.of, scale)
	return func() bt.Msg {
		data := encodeKitty(p.img, size)
		k.mu.Lock()
		defer k.mu.Unlock()
		im.loading = false
		if data == nil {
			im.failed = true
			return nil
		}
		if k.done {
			return nil
		}
		im.next = &kittyVersion{id: k.nextID(), size: size, data: data}
		return bt.RawMsg{Msg: k}
	}
}

func (k *kittyHost) nextID() uint32 {
	k.last = k.last%0xfffe + 1
	return k.base | k.last
}

func scaledSize(of image.Point, scale float64) image.Point {
	if scale >= kittyEnough {
		return of
	}
	return image.Pt(max(int(math.Ceil(float64(of.X)*scale)), 1), max(int(math.Ceil(float64(of.Y)*scale)), 1))
}

func scaledRect(r image.Rectangle, of, size image.Point) image.Rectangle {
	if of == size {
		return r
	}
	x := func(v int) int { return (2*v*size.X + of.X) / (2 * of.X) }
	y := func(v int) int { return (2*v*size.Y + of.Y) / (2 * of.Y) }
	out := image.Rect(x(r.Min.X), y(r.Min.Y), x(r.Max.X), y(r.Max.Y))
	if out.Dx() == 0 {
		out.Min.X = min(out.Min.X, size.X-1)
		out.Max.X = out.Min.X + 1
	}
	if out.Dy() == 0 {
		out.Min.Y = min(out.Min.Y, size.Y-1)
		out.Max.Y = out.Min.Y + 1
	}
	return out
}

func (k *kittyHost) resolve(p kittyPlace) (kittyShown, bool) {
	for _, c := range p.copies {
		im := k.images[c.key]
		if im == nil {
			continue
		}
		if im.next != nil {
			if im.now != nil && im.now.sent {
				k.dead = append(k.dead, im.now.id)
			}
			im.now, im.next = im.next, nil
		}
		if im.now == nil {
			continue
		}
		im.used = k.seq
		return kittyShown{key: c.key, id: im.now.id, at: p.at, src: scaledRect(c.src, c.of, im.now.size)}, true
	}
	for _, s := range k.shown {
		if im := k.images[s.key]; s.at == p.at && im != nil && im.now != nil && im.now.id == s.id {
			im.used = k.seq
			return s, true
		}
	}
	return kittyShown{}, false
}

func (k *kittyHost) String() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.done || k.wiped && time.Now().Before(k.hold) {
		return ""
	}
	ask := k.wiped && len(k.want) > 0
	if ask {
		k.wiped, k.shown = false, nil
		k.asked, k.lost, k.probe = map[uint32]bool{}, false, true
	}
	k.seq++
	parts := map[uint32]uint32{}
	want := make([]kittyShown, 0, len(k.want))
	var sends, out []byte
	for _, p := range k.want {
		s, ok := k.resolve(p)
		if !ok {
			continue
		}
		parts[s.id]++
		s.part = parts[s.id]
		want = append(want, s)
		if v := k.images[s.key].now; !v.sent {
			sends = appendKittyImage(sends, v)
			v.sent, v.data = true, nil
		} else if ask {
			k.asked[v.id] = true
		}
	}
	for _, s := range want {
		if slices.Contains(k.shown, s) {
			continue
		}
		if len(out) == 0 {
			out = append(out, "\x1b7"...)
		}
		out = appendKittyPlace(out, s, k.asked[s.id] && ask && s.part == 1)
	}
	if len(out) > 0 {
		out = append(out, "\x1b8"...)
	}
	for _, s := range k.shown {
		if !slices.ContainsFunc(want, func(q kittyShown) bool { return q.id == s.id && q.part == s.part }) {
			out = appendKittyDelete(out, s.id, s.part)
		}
	}
	k.shown = want
	for _, id := range k.dead {
		out = appendKittyDelete(out, id, 0)
	}
	k.dead = k.dead[:0]
	out = k.trim(out)
	if len(sends)+len(out) > 0 {
		k.turn = !k.turn
	}
	if len(out) == 0 {
		return string(sends)
	}
	return string(sends) + "\x1b[?2026h" + string(out) + "\x1b[?2026l"
}

func (k *kittyHost) reply(id uint32, answer string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.asked[id] {
		return
	}
	if answer != "OK" {
		k.lost = true
		return
	}
	delete(k.asked, id)
}

func (k *kittyHost) recover(round uint64) bt.Msg {
	for end := time.Now().Add(kittyReplies); ; time.Sleep(kittyPoll) {
		k.mu.Lock()
		if k.done || round != k.round {
			k.mu.Unlock()
			return nil
		}
		if k.probe && (len(k.asked) == 0 || k.lost) || time.Now().After(end) {
			break
		}
		k.mu.Unlock()
	}
	k.probe = false
	if len(k.asked) == 0 {
		k.mu.Unlock()
		return nil
	}
	k.asked, k.lost = nil, false
	type job struct {
		im   *kittyImage
		v    *kittyVersion
		img  image.Image
		data []byte
	}
	var jobs []job
	for key, im := range k.images {
		p, wanted := k.pics[key]
		switch {
		case im.now == nil || !im.now.sent:
		case wanted:
			jobs = append(jobs, job{im: im, v: im.now, img: p.img})
		case !im.loading:
			delete(k.images, key)
		default:
			im.now = nil
		}
	}
	k.mu.Unlock()
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Go(func() { jobs[i].data = encodeKitty(jobs[i].img, jobs[i].v.size) })
	}
	wg.Wait()
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, j := range jobs {
		if j.data != nil && j.im.now == j.v {
			j.v.data, j.v.sent = j.data, false
		}
	}
	k.shown = nil
	return bt.RawMsg{Msg: k}
}

func (k *kittyHost) trim(out []byte) []byte {
	for {
		held, pixels, old := 0, 0, ""
		for key, im := range k.images {
			for _, v := range [2]*kittyVersion{im.now, im.next} {
				if v != nil {
					held, pixels = held+1, pixels+v.size.X*v.size.Y
				}
			}
			if im.used < k.seq && !im.loading && !k.wants(key) && (old == "" || im.used < k.images[old].used) {
				old = key
			}
		}
		if held <= kittyHeld && pixels <= kittyHeldPixels || old == "" {
			return out
		}
		if v := k.images[old].now; v != nil && v.sent {
			out = appendKittyDelete(out, v.id, 0)
		}
		delete(k.images, old)
	}
}

func (k *kittyHost) wants(key string) bool {
	return slices.ContainsFunc(k.want, func(p kittyPlace) bool {
		return slices.ContainsFunc(p.copies[:], func(c kittyCopy) bool { return c.key == key })
	})
}

func (k *kittyHost) close() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []byte
	for _, im := range k.images {
		if im.now != nil && im.now.sent {
			out = appendKittyDelete(out, im.now.id, 0)
		}
	}
	for _, id := range k.dead {
		out = appendKittyDelete(out, id, 0)
	}
	k.done, k.images, k.pics, k.want, k.shown = true, nil, nil, nil, nil
	return string(out)
}

func appendKittyDelete(out []byte, id, part uint32) []byte {
	if part == 0 {
		out = append(out, "\x1b_Ga=d,d=I,q=2,i="...)
		out = strconv.AppendUint(out, uint64(id), 10)
		return append(out, "\x1b\\"...)
	}
	out = append(out, "\x1b_Ga=d,d=i,q=2,i="...)
	out = strconv.AppendUint(out, uint64(id), 10)
	out = append(out, ",p="...)
	out = strconv.AppendUint(out, uint64(part), 10)
	return append(out, "\x1b\\"...)
}

func appendKittyPlace(out []byte, p kittyShown, answer bool) []byte {
	num := func(s string, n int) {
		out = append(out, s...)
		out = strconv.AppendInt(out, int64(n), 10)
	}
	num("\x1b[", p.at.Y+1)
	num(";", p.at.X+1)
	if answer {
		num("H\x1b_Ga=p,C=1,i=", int(p.id))
	} else {
		num("H\x1b_Ga=p,q=2,C=1,i=", int(p.id))
	}
	num(",p=", int(p.part))
	num(",c=", p.at.W)
	num(",r=", p.at.H)
	num(",x=", p.src.Min.X)
	num(",y=", p.src.Min.Y)
	num(",w=", p.src.Dx())
	num(",h=", p.src.Dy())
	return append(out, "\x1b\\"...)
}

func appendKittyImage(out []byte, v *kittyVersion) []byte {
	data := v.data
	for first := true; first || len(data) > 0; first = false {
		n := min(len(data), kittyChunk)
		out = append(out, "\x1b_G"...)
		if first {
			out = append(out, "a=t,f=100,q=2,i="...)
			out = strconv.AppendUint(out, uint64(v.id), 10)
			out = append(out, ',')
		}
		if n < len(data) {
			out = append(out, "m=1;"...)
		} else {
			out = append(out, "m=0;"...)
		}
		out = append(out, data[:n]...)
		out = append(out, "\x1b\\"...)
		data = data[n:]
	}
	out = append(out, "\x1b_Ga=p,U=1,q=2,c=1,r=1,i="...)
	out = strconv.AppendUint(out, uint64(v.id), 10)
	out = append(out, ",p="...)
	out = strconv.AppendUint(out, kittyAnchor, 10)
	return append(out, "\x1b\\"...)
}
