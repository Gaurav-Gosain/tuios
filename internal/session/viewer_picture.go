package session

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"tuios.dev/vt"
)

const (
	maxViewerPictures = 32 << 20
	viewerPictureLife = 30 * time.Second
	replayPictureWait = time.Second
)

var viewerPictureHeld atomic.Pointer[func()]

type viewerPicture struct {
	home  *viewerPictures
	cmd   *vt.KittyCommand
	head  []byte
	m     *kittyLinkMedium
	spent bool
	asks  []*ptySubscriber
	done  chan struct{}

	mu      sync.Mutex
	n       int64
	size    [2]int
	out     []byte
	why     string
	refused map[*ptySubscriber]bool
	left    int
	dropped bool
}

type viewerPictures struct {
	mu      sync.Mutex
	live    []*viewerPicture
	bytes   int64
	queue   []*viewerPicture
	reading bool
}

func (d *Daemon) checkPictureFile(cs *connState, f *os.File, path string) error {
	if cs == nil {
		return nil
	}
	if !cs.viaLink {
		if verr := d.fileWaitRefusal(cs, path); verr != nil {
			return verr
		}
		return nil
	}
	if !d.linkPolicy(cs).Allows(config.LinkAllowFiles) {
		return errors.New("this machine does not let the other one read files")
	}
	if verr := d.checkLinkRead(cs, path); verr != nil {
		return verr
	}
	if verr := d.checkOpenedForLink(cs, f, path); verr != nil {
		return verr
	}
	return nil
}

func (sub *ptySubscriber) readsPictures(d *Daemon, cs *connState) {
	check := func(f *os.File, path string) error { return d.checkPictureFile(cs, f, path) }
	sub.pictureCheck.Store(&check)
	sub.mediaReader.Store(mediaFarReader)
}

func newViewerPicture(cmd *vt.KittyCommand, head []byte, m *kittyLinkMedium) *viewerPicture {
	return &viewerPicture{cmd: cmd, head: slices.Clone(head), m: m, done: make(chan struct{})}
}

func (v *viewerPicture) ask(sub *ptySubscriber) {
	v.asks = append(v.asks, sub)
	v.left++
}

type openPicture struct {
	m       *kittyLinkMedium
	size    [2]int
	refused map[*ptySubscriber]bool
	why     string
}

func (v *viewerPicture) open() openPicture {
	o := openPicture{m: v.m}
	if o.m == nil {
		o.m, _ = openKittyLinkMedium(v.cmd, nil)
	}
	if o.m == nil {
		o.why = daemonclient.PictureGone
		return o
	}
	if v.cmd.Medium == vt.KittyMediumFile {
		o.refused = make(map[*ptySubscriber]bool)
		for _, sub := range v.asks {
			if check := sub.pictureCheck.Load(); check != nil && (*check)(o.m.f, o.m.name) != nil {
				o.refused[sub] = true
			}
		}
		if len(o.refused) == len(v.asks) {
			o.why = daemonclient.PictureNoRight
		}
	}
	if v.cmd.Format != vt.KittyFormatPNG || v.cmd.Compression != vt.KittyCompressionNone {
		return o
	}
	var head [pngHeadBytes]byte
	if _, err := o.m.f.ReadAt(head[:], int64(max(v.cmd.Offset, 0))); err == nil && string(head[:8]) == pngSignature {
		o.size = [2]int{int(binary.BigEndian.Uint32(head[16:])), int(binary.BigEndian.Uint32(head[20:]))}
	}
	return o
}

func (v *viewerPicture) openTimed() {
	if v.m == nil && kittyLinkStuck.Load() >= kittyLinkMaxStuck {
		v.why = daemonclient.PictureGone
		return
	}
	var (
		mu   sync.Mutex
		late bool
		got  openPicture
	)
	ok := kittyLinkBounded(kittyLinkOpenBudget, func() {
		o := v.open()
		mu.Lock()
		defer mu.Unlock()
		if late {
			if o.m != nil {
				o.m.release(!v.spent)
			}
			return
		}
		got = o
	})
	mu.Lock()
	defer mu.Unlock()
	if !ok && got.m == nil {
		late = true
		v.why = daemonclient.PictureGone
		return
	}
	v.m, v.size, v.refused, v.why = got.m, got.size, got.refused, got.why
	if v.m != nil {
		v.n = v.m.n
	}
}

func (v *viewerPicture) read() {
	buf, _ := kittyReplayReadBufs.Get().(*[]byte)
	if buf == nil {
		buf = new([]byte)
	}
	defer kittyReplayReadBufs.Put(buf)
	if int64(cap(*buf)) < v.n {
		*buf = make([]byte, v.n)
	}
	data := (*buf)[:v.n]
	if _, err := io.ReadFull(v.m.f, data); err != nil {
		v.fail(daemonclient.PictureGone)
		return
	}
	if !isPicture(v.cmd, data) {
		v.fail(daemonclient.PictureNotOne)
		return
	}
	out := make([]byte, 0, len(v.head)+16+base64.StdEncoding.EncodedLen(len(data)))
	out = append(out, "\x1b_"...)
	out = appendKittyKeys(out, v.head, "tSO", "t=d")
	out = base64.StdEncoding.AppendEncode(out, data)
	out = append(out, "\x1b\\"...)
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.dropped {
		v.out = out
	}
}

func (v *viewerPicture) fail(why string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.why == "" {
		v.why = why
	}
}

const maxQueuedPictures = 256

func (p *PTY) queuePictures(batch []*viewerPicture) {
	h := &p.pictures
	for _, v := range batch {
		v.home = h
	}
	h.mu.Lock()
	h.queue = append(h.queue, batch...)
	var over []*viewerPicture
	if n := len(h.queue) - maxQueuedPictures; n > 0 {
		over = slices.Clone(h.queue[:n])
		h.queue = slices.Delete(h.queue, 0, n)
	}
	start := !h.reading
	h.reading = true
	h.mu.Unlock()
	for _, v := range over {
		v.skip(daemonclient.PictureTooMuch)
	}
	if start {
		go p.readQueuedPictures()
	}
}

func (p *PTY) readQueuedPictures() {
	h := &p.pictures
	for {
		h.mu.Lock()
		batch := h.queue
		h.queue = nil
		h.reading = len(batch) > 0
		h.mu.Unlock()
		if len(batch) == 0 {
			return
		}
		if hook := viewerPictureHeld.Load(); hook != nil {
			(*hook)()
		}
		h.read(batch)
	}
}

func (v *viewerPicture) skip(why string) {
	if v.m != nil {
		v.m.release(!v.spent)
	}
	v.why = why
	close(v.done)
}

func (h *viewerPictures) read(batch []*viewerPicture) {
	var kept []*viewerPicture
	total := int64(0)
	for _, v := range slices.Backward(batch) {
		if total >= maxViewerPictures {
			v.skip(daemonclient.PictureTooMuch)
			continue
		}
		v.openTimed()
		switch {
		case v.why != "":
			v.skip(v.why)
		case total+v.n > maxViewerPictures:
			v.skip(daemonclient.PictureTooMuch)
		default:
			total += v.n
			kept = append(kept, v)
		}
	}
	h.hold(kept, total)
	for _, files := range []bool{false, true} {
		for _, v := range slices.Backward(kept) {
			if (v.cmd.Medium == vt.KittyMediumFile) != files {
				continue
			}
			if !kittyLinkBounded(kittyLinkOpenBudget, func() {
				defer v.m.release(!v.spent)
				v.read()
			}) {
				v.fail(daemonclient.PictureGone)
			}
			close(v.done)
		}
	}
	if len(kept) > 0 {
		time.AfterFunc(viewerPictureLife, func() {
			for _, v := range kept {
				h.drop(v)
			}
		})
	}
}

func (h *viewerPictures) hold(add []*viewerPicture, total int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.live) > 0 && h.bytes+total > maxViewerPictures {
		h.dropLocked(0)
	}
	h.live = append(h.live, add...)
	h.bytes += total
}

func (h *viewerPictures) drop(v *viewerPicture) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := slices.Index(h.live, v); i >= 0 {
		h.dropLocked(i)
	}
}

func (h *viewerPictures) dropLocked(i int) {
	v := h.live[i]
	h.live = slices.Delete(h.live, i, i+1)
	h.bytes -= v.n
	v.mu.Lock()
	defer v.mu.Unlock()
	v.dropped, v.out = true, nil
	if v.why == "" {
		v.why = daemonclient.PictureTooMuch
	}
}

func (v *viewerPicture) answer(sub *ptySubscriber) (out []byte, why string) {
	<-v.done
	defer v.leave()
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.refused[sub]:
		return nil, daemonclient.PictureNoRight
	case v.why != "":
		return nil, v.why
	}
	return v.out, ""
}

func (v *viewerPicture) leave() {
	v.mu.Lock()
	v.left--
	last := v.left <= 0
	v.mu.Unlock()
	if last {
		v.home.drop(v)
	}
}

func (l *kittyReplayLog) handPictures(pics []*viewerPicture) {
	late := time.NewTimer(replayPictureWait)
	defer late.Stop()
	for _, v := range pics {
		select {
		case <-v.done:
		case <-late.C:
			return
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pics = pics
}

func (l *kittyReplayLog) leavePictures(pics []*viewerPicture) {
	l.mu.Lock()
	l.pics = nil
	l.mu.Unlock()
	for _, v := range pics {
		v.leave()
	}
}

func (v *viewerPicture) mark(why string) daemonclient.PaneGraphics {
	add := ""
	if v.size[0] > 0 && v.size[1] > 0 {
		add = "s=" + strconv.Itoa(v.size[0]) + ",v=" + strconv.Itoa(v.size[1])
	}
	drop := "tSO"
	if add != "" {
		drop = "tSOsv"
	}
	return daemonclient.PaneGraphics{Kitty: appendKittyKeys(nil, v.head, drop, add), Refused: why}
}
