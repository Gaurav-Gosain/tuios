package session

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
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
	maxDaemonPictures = 128 << 20
	viewerPictureLife = 30 * time.Second
	viewerPictureTime = 5 * time.Second
	replayPictureWait = time.Second
)

var pictureReads = make(chan struct{}, 4)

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
	inside  int64
	refused map[*ptySubscriber]bool
	left    int
	busy    int
	old     bool
	dropped bool
}

type viewerPictures struct {
	mu      sync.Mutex
	queue   []*viewerPicture
	reading bool
	inflate rateBudget
	bytes   int64
}

type pictureShelf struct {
	mu    sync.Mutex
	live  []*viewerPicture
	bytes int64
}

var heldPictures pictureShelf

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
	if f == nil {
		return nil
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
	inside  int64
	refused map[*ptySubscriber]bool
	why     string
}

func (v *viewerPicture) refusals(f *os.File, before map[*ptySubscriber]bool) map[*ptySubscriber]bool {
	refused := make(map[*ptySubscriber]bool)
	for _, sub := range v.asks {
		check := sub.pictureCheck.Load()
		if before[sub] || check != nil && (*check)(f, filepath.Clean(v.cmd.FilePath)) != nil {
			refused[sub] = true
		}
	}
	return refused
}

func (v *viewerPicture) open(refused map[*ptySubscriber]bool) openPicture {
	o := openPicture{m: v.m, refused: refused}
	if len(refused) > 0 && len(refused) == len(v.asks) {
		o.why = daemonclient.PictureNoRight
		return o
	}
	if o.m == nil {
		o.m, _ = openKittyLinkMedium(v.cmd, nil)
	}
	if o.m == nil {
		o.why = daemonclient.PictureGone
		return o
	}
	if v.cmd.Medium == vt.KittyMediumFile {
		if o.refused = v.refusals(o.m.f, refused); len(o.refused) == len(v.asks) {
			o.why = daemonclient.PictureNoRight
			return o
		}
	}
	head := make([]byte, pngInfoBytes)
	n, _ := o.m.f.ReadAt(head, int64(max(v.cmd.Offset, 0)))
	head = head[:n]
	if v.cmd.Format == vt.KittyFormatPNG && v.cmd.Compression == vt.KittyCompressionNone && pngInfo(head) != nil {
		o.size = [2]int{int(binary.BigEndian.Uint32(head[16:])), int(binary.BigEndian.Uint32(head[20:]))}
	}
	if o.inside = insideOf(v.cmd, head); o.inside > maxPictureInside {
		o.why = daemonclient.PictureTooMuch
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
		var refused map[*ptySubscriber]bool
		if v.cmd.Medium == vt.KittyMediumFile {
			refused = v.refusals(nil, nil)
			mu.Lock()
			got.refused = refused
			mu.Unlock()
		}
		o := v.open(refused)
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
		v.refused, v.why = got.refused, daemonclient.PictureGone
		return
	}
	v.m, v.size, v.inside, v.refused, v.why = got.m, got.size, got.inside, got.refused, got.why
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
	if data = pictureIn(v.cmd, data); data == nil {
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
	total, start := int64(0), time.Now()
	for _i := len(batch) - 1; _i >= 0; _i-- {
		v := batch[_i]
		if total >= maxViewerPictures || time.Since(start) > viewerPictureTime {
			v.skip(daemonclient.PictureTooMuch)
			continue
		}
		v.openTimed()
		switch {
		case v.why != "":
			v.skip(v.why)
		case total+v.n > maxViewerPictures, !h.inflate.spend(v.inside, pictureInflateRate, pictureInflateBurst):
			v.skip(daemonclient.PictureTooMuch)
		default:
			total += v.n
			kept = append(kept, v)
		}
	}
	kept = heldPictures.hold(h, kept)
	for _, files := range []bool{false, true} {
		for _i := len(kept) - 1; _i >= 0; _i-- {
			v := kept[_i]
			if (v.cmd.Medium == vt.KittyMediumFile) != files {
				continue
			}
			v.readTimed(start)
			close(v.done)
		}
	}
	if len(kept) > 0 {
		time.AfterFunc(viewerPictureLife, func() {
			for _, v := range kept {
				heldPictures.expire(v)
			}
		})
	}
}

func (v *viewerPicture) readTimed(start time.Time) {
	pictureReads <- struct{}{}
	defer func() { <-pictureReads }()
	if time.Since(start) > viewerPictureTime {
		v.m.release(!v.spent)
		v.fail(daemonclient.PictureTooMuch)
		return
	}
	if !kittyLinkBounded(kittyLinkOpenBudget, func() {
		defer v.m.release(!v.spent)
		v.read()
	}) {
		v.fail(daemonclient.PictureGone)
	}
}

func (v *viewerPicture) held() int64 { return int64(base64.StdEncoding.EncodedLen(int(v.n))) }

func (v *viewerPicture) inHand() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.busy > 0
}

func (s *pictureShelf) hold(h *viewerPictures, add []*viewerPicture) []*viewerPicture {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range add {
		h.bytes += v.n
		s.bytes += v.held()
	}
	for len(add) > 0 && (h.bytes > maxViewerPictures || s.bytes > maxDaemonPictures) {
		pane := h.bytes > maxViewerPictures
		i := -1
		for idx, v := range s.live {
			if (!pane || v.home == h) && !v.inHand() {
				i = idx
				break
			}
		}
		if i >= 0 {
			s.dropLocked(i)
			continue
		}
		v := add[len(add)-1]
		add = add[:len(add)-1]
		h.bytes -= v.n
		s.bytes -= v.held()
		v.skip(daemonclient.PictureTooMuch)
	}
	for _i := len(add) - 1; _i >= 0; _i-- {
		v := add[_i]
		s.live = append(s.live, v)
	}
	return add
}

func (s *pictureShelf) drop(v *viewerPicture) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.Index(s.live, v); i >= 0 {
		s.dropLocked(i)
	}
}

func (s *pictureShelf) expire(v *viewerPicture) {
	v.mu.Lock()
	v.old = true
	busy := v.busy > 0
	v.mu.Unlock()
	if !busy {
		s.drop(v)
	}
}

func (s *pictureShelf) dropLocked(i int) {
	v := s.live[i]
	s.live = slices.Delete(s.live, i, i+1)
	s.bytes -= v.held()
	v.home.bytes -= v.n
	v.mu.Lock()
	defer v.mu.Unlock()
	v.dropped, v.out = true, nil
	if v.why == "" {
		v.why = daemonclient.PictureTooMuch
	}
}

func (v *viewerPicture) give(sub *ptySubscriber) (out []byte, why string) {
	<-v.done
	v.mu.Lock()
	defer v.mu.Unlock()
	v.busy++
	switch {
	case v.refused[sub]:
		return nil, daemonclient.PictureNoRight
	case v.why != "":
		return nil, v.why
	}
	return v.out, ""
}

func (v *viewerPicture) gave() {
	v.mu.Lock()
	v.busy--
	old := v.old && v.busy == 0
	v.mu.Unlock()
	if old {
		heldPictures.drop(v)
	}
	v.leave()
}

func (v *viewerPicture) answer(sub *ptySubscriber) (out []byte, why string) {
	defer v.gave()
	return v.give(sub)
}

func (v *viewerPicture) leave() {
	v.mu.Lock()
	v.left--
	last := v.left <= 0
	v.mu.Unlock()
	if last {
		heldPictures.drop(v)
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
	if why != daemonclient.PictureNoRight && v.size[0] > 0 && v.size[1] > 0 {
		add = "s=" + strconv.Itoa(v.size[0]) + ",v=" + strconv.Itoa(v.size[1])
	}
	drop := "tSO"
	if add != "" {
		drop = "tSOsv"
	}
	return daemonclient.PaneGraphics{Kitty: appendKittyKeys(nil, v.head, drop, add), Refused: why}
}
