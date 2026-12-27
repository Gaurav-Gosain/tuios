package trpserver

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// MinImage is the smallest image, in bytes, that the server takes out of
// pane output and sends by hash. A smaller one stays in the output.
const MinImage = 16 << 10

// ImageBudget is how many bytes of images the server holds for one session,
// for the references in its output rings. An image past it stays in the
// output.
const ImageBudget = 64 << 20

// MaxPaneImages is how many image references the server holds for one pane.
// The oldest go first, and a client that has not read them resumes from a
// snapshot.
const MaxPaneImages = 4096

const (
	maxAPC      = 16 << 20
	maxKeyValue = 11
	kittyKeys   = "aqftSOsvoiIpxywhXYcrCUzPQHV"
	refOverhead = 256
)

var (
	apcStart = []byte("\x1b_G")
	apcEnd   = []byte("\x1b\\")
)

type imageCut struct {
	hold    []byte
	scanned int
	keys    string
	raw     []byte
	data    []byte
	active  bool
}

func (c *imageCut) feed(p []byte, text func([]byte), image func(keys string, data []byte) bool) {
	buf := p
	from := 0
	owned := false
	if len(c.hold) > 0 {
		if bytes.HasPrefix(c.hold, apcStart) {
			from = c.scanned
		}
		buf = append(c.hold, p...)
		c.hold, c.scanned, owned = nil, 0, true
	}
	for len(buf) > 0 {
		i := bytes.Index(buf, apcStart)
		if i < 0 {
			keep := partialPrefix(buf)
			if c.active && len(buf) > keep {
				c.abort(text)
			}
			text(buf[:len(buf)-keep])
			c.hold = append([]byte(nil), buf[len(buf)-keep:]...)
			return
		}
		if i > 0 {
			if c.active {
				c.abort(text)
			}
			text(buf[:i])
			buf = buf[i:]
		}
		end := bytes.Index(buf[len(apcStart)+from:], apcEnd)
		if end >= 0 {
			end += from
		}
		from = 0
		if end < 0 {
			if len(buf)+len(c.raw) > maxAPC {
				c.abort(text)
				text(buf)
				return
			}
			if owned {
				c.hold = buf
			} else {
				c.hold = append([]byte(nil), buf...)
			}
			c.scanned = max(0, len(buf)-len(apcStart)-(len(apcEnd)-1))
			return
		}
		n := len(apcStart) + end + len(apcEnd)
		c.command(buf[:n], buf[len(apcStart):len(apcStart)+end], text, image)
		buf = buf[n:]
	}
}

func (c *imageCut) size() int { return cap(c.hold) + cap(c.raw) + cap(c.data) }

func (c *imageCut) flush(text func([]byte)) {
	c.abort(text)
	hold := c.hold
	c.hold, c.scanned = nil, 0
	if len(hold) > 0 {
		text(hold)
	}
}

func partialPrefix(b []byte) int {
	for k := min(len(apcStart)-1, len(b)); k > 0; k-- {
		if bytes.HasPrefix(apcStart, b[len(b)-k:]) {
			return k
		}
	}
	return 0
}

func (c *imageCut) command(apc, body []byte, text func([]byte), image func(string, []byte) bool) {
	ctrl, payload, _ := bytes.Cut(body, []byte(";"))
	keys, more, transmit := transmitKeys(string(ctrl))
	if c.active && !continuation(string(ctrl)) {
		c.abort(text)
	}
	if !c.active {
		if !transmit {
			text(apc)
			return
		}
		c.active, c.keys, c.raw, c.data = true, keys, nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(string(payload))
	if err != nil || len(c.raw)+len(apc) > maxAPC {
		c.raw = append(c.raw, apc...)
		c.abort(text)
		return
	}
	c.raw = append(c.raw, apc...)
	c.data = append(c.data, data...)
	if more {
		return
	}
	if len(c.data) < MinImage || !image(c.keys, c.data) {
		text(c.raw)
	}
	c.active, c.raw, c.data, c.keys = false, nil, nil, ""
}

func (c *imageCut) abort(text func([]byte)) {
	if len(c.raw) > 0 {
		text(c.raw)
	}
	c.active, c.raw, c.data, c.keys = false, nil, nil, ""
}

func transmitKeys(ctrl string) (keys string, more, ok bool) {
	action, medium := "t", "d"
	var kept []string
	for kv := range strings.SplitSeq(ctrl, ",") {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "a":
			action = v
		case "t":
			medium = v
		case "m":
			more = v == "1"
			continue
		}
		if len(k) != 1 || !strings.Contains(kittyKeys, k) {
			continue
		}
		if !plainValue(v) {
			return "", false, false
		}
		i := -1
		for idx, o := range kept {
			if o[0] == k[0] {
				i = idx
				break
			}
		}
		if i >= 0 {
			kept[i] = k + "=" + v
			continue
		}
		kept = append(kept, k+"="+v)
	}
	if (action != "t" && action != "T") || medium != "d" {
		return "", false, false
	}
	return strings.Join(kept, ","), more, true
}

func plainValue(v string) bool {
	if v == "" || len(v) > maxKeyValue {
		return false
	}
	for i := range len(v) {
		c := v[i]
		if c != '-' && (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}

func continuation(ctrl string) bool {
	for kv := range strings.SplitSeq(ctrl, ",") {
		k, _, _ := strings.Cut(kv, "=")
		if k != "m" && k != "q" && k != "" {
			return false
		}
	}
	return true
}

func imageRef(pane, keys string, hash []byte) session.ImageRef {
	ref := session.ImageRef{Pane: pane, Hash: hash, Keys: keys}
	for kv := range strings.SplitSeq(keys, ",") {
		k, v, _ := strings.Cut(kv, "=")
		n, _ := strconv.ParseUint(v, 10, 32)
		switch k {
		case "i":
			ref.ImageID = uint32(n)
		case "p":
			ref.PlacementID = uint32(n)
		case "c":
			ref.Cols = uint32(n)
		case "r":
			ref.Rows = uint32(n)
		}
	}
	return ref
}

type heldImage struct {
	data []byte
	refs int
}

type imageStore struct {
	mu     sync.Mutex
	images map[string]*heldImage
	size   int
	budget int
	stamp  uint64
	byPane map[string][]uint64

	memory  *trplink.Budget
	taken   int
	partial map[string]int
	closed  bool
}

func refCost(pane, keys string) int { return refOverhead + 2*(len(pane)+len(keys)) }

func (s *imageStore) takeLocked(n int) bool {
	if s.closed || (s.memory != nil && !s.memory.TakeSpare(n)) {
		return false
	}
	s.taken += n
	return true
}

func (s *imageStore) giveLocked(n int) {
	if s.closed {
		return
	}
	s.taken -= n
	if s.memory != nil {
		s.memory.Release(n)
	}
}

func (s *imageStore) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.giveLocked(s.taken)
	s.closed = true
	s.images, s.byPane, s.partial, s.size = nil, nil, nil, 0
}

func (s *imageStore) refs(pane string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.byPane[pane])
}

func (s *imageStore) holdPartial(pane string, n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n < MinImage {
		n = 0
	}
	was := s.partial[pane]
	switch {
	case n == was:
		return true
	case n < was:
		s.giveLocked(was - n)
	case !s.takeLocked(n - was):
		return false
	}
	if s.closed {
		return false
	}
	if s.partial == nil {
		s.partial = map[string]int{}
	}
	s.partial[pane] = n
	return true
}

func (s *imageStore) get(hash []byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h := s.images[string(hash)]; h != nil {
		return h.data
	}
	return nil
}

type imageSends struct {
	mu      sync.Mutex
	held    map[string]bool
	nextID  uint64
	sending map[*linkConn]map[string]chan struct{}
}

func (s *imageStore) add(pane, keys string, data []byte) ([]byte, bool) {
	sum := sha256.Sum256(data)
	key := string(sum[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, false
	}
	if s.images == nil {
		s.images = map[string]*heldImage{}
	}
	if s.budget == 0 {
		s.budget = ImageBudget
		if n, err := strconv.Atoi(testknob.String("trp_image_budget")); err == nil && n > 0 {
			s.budget = n
		}
	}
	h := s.images[key]
	cost := refCost(pane, keys)
	if h == nil {
		if s.size+len(data) > s.budget {
			return nil, false
		}
		cost += len(data)
	}
	if !s.takeLocked(cost) {
		return nil, false
	}
	if h == nil {
		h = &heldImage{data: append([]byte(nil), data...)}
		s.images[key] = h
		s.size += len(data)
	}
	h.refs++
	if s.byPane == nil {
		s.byPane = map[string][]uint64{}
	}
	s.stamp++
	s.byPane[pane] = append(s.byPane[pane], s.stamp)
	return sum[:], true
}

func (s *imageStore) oldestPane() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var pane string
	var oldest uint64
	for p, stamps := range s.byPane {
		if len(stamps) > 0 && (pane == "" || stamps[0] < oldest) {
			pane, oldest = p, stamps[0]
		}
	}
	return pane, pane != ""
}

func (s *imageStore) drop(ref session.ImageRef) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if stamps := s.byPane[ref.Pane]; len(stamps) > 0 {
		s.byPane[ref.Pane] = stamps[1:]
		s.giveLocked(refCost(ref.Pane, ref.Keys))
	}
	key := string(ref.Hash)
	h := s.images[key]
	if h == nil {
		return
	}
	if h.refs--; h.refs <= 0 {
		delete(s.images, key)
		s.size -= len(h.data)
		s.giveLocked(len(h.data))
	}
}

func (a *attachment) addImage(pane, keys string, ring *session.OutputRing, img []byte) ([]byte, bool) {
	for a.images.refs(pane) >= MaxPaneImages {
		if !ring.DropOldestImage() {
			return nil, false
		}
	}
	hash, ok := a.images.add(pane, keys, img)
	for !ok && a.dropOldestImage() {
		hash, ok = a.images.add(pane, keys, img)
	}
	return hash, ok
}

func (a *attachment) cutImages(pane string, data []byte) {
	ring := a.ring(pane)
	v := a.view(pane)
	a.mu.Lock()
	cut := a.cuts[pane]
	if cut == nil {
		cut = &imageCut{}
		a.cuts[pane] = cut
	}
	a.mu.Unlock()
	text := func(b []byte) {
		a.cutText(pane, b)
		switch {
		case len(b) == 0:
		case v != nil:
			v.write(b)
		default:
			_, _ = ring.Write(b)
		}
	}
	cut.feed(data, text, func(keys string, img []byte) bool {
		hash, ok := a.addImage(pane, keys, ring, img)
		if !ok {
			a.cs.s.cfg.Logf("trp: no room to hold an image of %d bytes, so it stays in the output", len(img))
			return false
		}
		ref := imageRef(pane, keys, hash)
		a.place(pane, ring, ref, v, img)
		ring.AddRef(ref)
		if v != nil {
			v.noteImage()
			v.layOutImage(keys)
		}
		return true
	})
	for !a.images.holdPartial(pane, cut.size()) {
		if a.dropOldestImage() {
			continue
		}
		cut.flush(text)
		a.images.holdPartial(pane, 0)
		return
	}
}

func (a *attachment) dropOldestImage() bool {
	pane, ok := a.images.oldestPane()
	if !ok {
		return false
	}
	a.mu.Lock()
	r := a.rings[pane]
	a.mu.Unlock()
	return r != nil && r.DropOldestImage()
}

type placement struct {
	seq   uint64
	hash  string
	keys  string
	x, y  int
	cover bool
	moved bool
}

func (a *attachment) cutText(pane string, b []byte) {
	if !movesScreen(b) {
		return
	}
	a.mu.Lock()
	if a.moved == nil {
		a.moved = map[string]bool{}
	}
	a.moved[pane] = true
	a.mu.Unlock()
}

func (a *attachment) place(pane string, ring *session.OutputRing, ref session.ImageRef, v *paneView, img []byte) {
	p := placement{seq: ring.End(), hash: string(ref.Hash), keys: ref.Keys}
	if v != nil {
		var ok bool
		p.x, p.y, ok = v.cursor()
		p.cover = ok && ref.ImageID == 0 && ref.PlacementID == 0 && opaque(ref.Keys, img)
	}
	start := ring.Start()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.placed == nil {
		a.placed = map[string][]placement{}
	}
	p.moved = a.moved[pane]
	delete(a.moved, pane)
	list := a.placed[pane]
	n := 0
	for n < len(list) && (list[n].seq < start || len(list)-n >= maxPlacements) {
		n++
	}
	a.placed[pane] = append(list[n:], p)
}

const maxPlacements = 1024

func (a *attachment) coverFor(ref session.ImageRef) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := a.placed[ref.Pane]
	i := len(list) - 1
	for i >= 0 && (list[i].seq != ref.Seq || list[i].hash != string(ref.Hash)) {
		i--
	}
	if i < 0 {
		return nil
	}
	p, j := list[i], i
	for k := i + 1; k < len(list); k++ {
		e := list[k]
		if e.moved || !e.cover || e.keys != p.keys || e.x != p.x || e.y != p.y {
			break
		}
		j = k
	}
	if j == i {
		return nil
	}
	return []byte(list[j].hash)
}

func opaque(keys string, img []byte) bool {
	switch imageFormat(keys) {
	case "rgb":
		return true
	case "rgba":
		for i := 3; i < len(img); i += 4 {
			if img[i] != 0xff {
				return false
			}
		}
		return len(img) > 0
	}
	return false
}

func movesScreen(b []byte) bool {
	if bytes.IndexByte(b, '\n') >= 0 || bytes.IndexByte(b, '\v') >= 0 || bytes.IndexByte(b, '\f') >= 0 {
		return true
	}
	for i := 0; i+1 < len(b); i++ {
		if b[i] != 0x1b {
			continue
		}
		switch b[i+1] {
		case 'D', 'E', 'M', 'c':
			return true
		case '[':
			j := i + 2
			for j < len(b) && b[j] >= 0x20 && b[j] <= 0x3f {
				j++
			}
			if j < len(b) {
				switch b[j] {
				case 'S', 'T', 'L', 'M', 'r', 'J':
					return true
				}
			}
		}
	}
	return false
}

func (a *attachment) imageFor(lc *linkConn, ref session.ImageRef) session.ImageRef {
	if h := a.coverFor(ref); h != nil {
		ref.Hash = h
	}
	sent, ok := a.sendImage(lc, ref)
	if !ok {
		return session.ImageRef{}
	}
	if sent != nil {
		select {
		case <-sent:
		case <-lc.ctx.Done():
		}
	}
	return ref
}

// sendImage reports false if the ring evicted the pixels after the stream
// read the reference. A client that already holds the image can still use it.
func (a *attachment) sendImage(lc *linkConn, ref session.ImageRef) (<-chan struct{}, bool) {
	cs := a.cs
	s := &cs.sends
	key := string(ref.Hash)
	short := hex.EncodeToString(ref.Hash[:4])
	s.mu.Lock()
	if s.held[key] {
		s.mu.Unlock()
		cs.s.cfg.Logf("trp: image %s is held by the client, sent by reference", short)
		return nil, true
	}
	if s.sending == nil {
		s.sending = map[*linkConn]map[string]chan struct{}{}
	}
	if s.sending[lc] == nil {
		s.sending[lc] = map[string]chan struct{}{}
		go func() {
			<-lc.ctx.Done()
			s.mu.Lock()
			delete(s.sending, lc)
			s.mu.Unlock()
		}()
	}
	if on := s.sending[lc][key]; on != nil {
		s.mu.Unlock()
		return on, true
	}
	data := a.images.get(ref.Hash)
	if data == nil {
		s.mu.Unlock()
		return nil, false
	}
	pushed := make(chan struct{})
	s.sending[lc][key] = pushed
	s.nextID++
	id := s.nextID
	s.mu.Unlock()
	go func() {
		defer close(pushed)
		ok, sent := cs.pushImage(lc, ref, id, data)
		s.mu.Lock()
		if ok {
			if s.held == nil {
				s.held = map[string]bool{}
			}
			s.held[key] = true
		}
		if m := s.sending[lc]; m != nil {
			delete(m, key)
		}
		s.mu.Unlock()
		if ok {
			cs.s.cfg.Logf("trp: sent image %s (%d bytes, %d on the wire) to the client", short, len(data), sent)
		}
	}()
	return pushed, true
}

func (cs *clientSession) pushImage(lc *linkConn, ref session.ImageRef, id uint64, data []byte) (bool, int) {
	st, err := session.OpenStream(lc.ctx, lc.c, session.StreamOpen{Family: uint32(frame.FamilyGraphics), Pane: ref.Pane, Transfer: id}, lc.pacer)
	if err != nil {
		return false, 0
	}
	begin := session.ImageBegin{Image: id, Format: imageFormat(ref.Keys)}
	var wire []byte
	if lc.deflate && begin.Format != "png" && !strings.Contains(ref.Keys, "o=z") {
		wire = trplink.CompressImage(data)
	}
	sent := len(data)
	if wire != nil {
		sent = len(wire)
		err = session.SendImageEncoded(st, begin, data, "deflate", wire)
	} else {
		err = session.SendImage(st, begin, data)
	}
	if err != nil {
		st.Abort(session.CodeOK)
		return false, 0
	}
	_ = st.SetReadDeadline(time.Now().Add(time.Minute))
	have, err := session.ReadImageHave(st)
	_ = st.Close()
	return err == nil && len(have.Hashes) > 0 && bytes.Equal(have.Hashes[0], ref.Hash), sent
}

func imageFormat(keys string) string {
	for kv := range strings.SplitSeq(keys, ",") {
		if k, v, _ := strings.Cut(kv, "="); k == "f" {
			switch v {
			case "100":
				return "png"
			case "24":
				return "rgb"
			}
		}
	}
	return "rgba"
}
