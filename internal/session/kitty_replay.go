package session

import (
	"bytes"
	"encoding/base64"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/vt"
)

// Kitty images for a client that attaches later.
//
// A kitty image is drawn by the host terminal, not by tuios, and the snapshot a
// client restores a pane from holds cells and no images. A client that
// attaches, or switches back to a session, rebuilt the pane's text and lost
// every picture in it (#2616): the program sent the image once, to the client
// that was attached then, and has no reason to send it again.
//
// So the daemon keeps the graphics commands of each pane, as the program sent
// them, with the cell each one was given at: the cursor, on the main screen
// counted from the start of the scrollback. A client that restores a pane asks
// for them and runs them through its own passthrough at those cells, which
// places each image as if the program had just sent it (see the app's
// kitty_replay.go).
//
// The log keeps only what can still be on the screen:
//   - A new upload of a named image replaces the old one, and its placements
//     go with it, as they do in kitty. A program that animates under one id
//     keeps one frame, in one buffer.
//   - A delete of all images, of one image or of a range of ids takes the
//     commands it deletes out of the log. A delete by cell, column, row or
//     z-index is kept and replayed: the daemon does not know how many cells
//     an image covers.
//   - A screen clear drops the commands of that screen, a full reset those of
//     both, and leaving or entering the alternate screen those of the
//     alternate screen.
//   - A command whose row left the scrollback goes with the next command.
//
// A shared memory object or a temporary file is deleted once the host has
// read it, so it is read here as the command arrives and kept as a direct
// upload, within a read budget per pane (directUpload). A file stays, and its
// path is kept: a client reads it again through its own checks. Animation
// frames are not kept: the client gets the image as it was uploaded.
//
// Nothing runs while a pane is idle. Each command costs one copy of its bytes,
// bounded by kittyReplayPaneBytes per pane and kittyReplayTotalBytes for the
// daemon. Past either bound the oldest commands go first.
//
// An image drawn with Unicode placeholder cells does not come back yet: the
// daemon's emulator drops placeholder cells, so the snapshot has no cells for
// the image to fill.

const (
	// kittyReplayPaneBytes bounds the commands one pane keeps.
	kittyReplayPaneBytes = 16 << 20
	// kittyReplayTotalBytes bounds the commands every pane of the daemon
	// keeps together.
	kittyReplayTotalBytes = 64 << 20
	// kittyReplayReadRate and kittyReplayReadBurst bound the bytes one pane's
	// shared memory and temporary file uploads are read at, per second and at
	// once. yazi sends a preview this way at each move, which is well under
	// it. A video sent this way is over it, and most of its frames are not
	// kept.
	kittyReplayReadRate  = 16 << 20
	kittyReplayReadBurst = 32 << 20
)

// KittyReplay is one graphics command a client runs again when it restores a
// pane.
type KittyReplay struct {
	// Body is the APC body, from the G to the byte before ESC \.
	Body []byte `json:"body"`
	// Row is the screen row the command was given at, counted from the top
	// of the screen the snapshot shows. A row above it is in the scrollback,
	// so it is negative.
	Row int `json:"row"`
	// Col is the cursor column.
	Col int `json:"col"`
}

// kittyReplayEntry is one kept command.
type kittyReplayEntry struct {
	body  []byte
	image uint32 // the guest's image id, or 0 for an unnamed upload
	place uint32 // the guest's placement id, for a=p
	act   vt.KittyGraphicsAction
	alt   bool
	row   int64 // main screen: scrollback base + scrollback length + cursor row. Alternate screen: cursor row.
	col   int
	seq   uint64
}

// kittyReplayLog is the kept commands of one pane.
type kittyReplayLog struct {
	mu      sync.Mutex
	entries []kittyReplayEntry
	bytes   int
	// chunks says an upload sent in chunks is open, and chunkKeep whether
	// its first chunk was kept. Later chunks carry no keys of their own.
	chunks, chunkKeep bool
	chunkImage        uint32
	chunkAct          vt.KittyGraphicsAction
	// first is the oldest scrollback row the log has pruned to.
	first int64
	// elsewhere says the pane runs on another machine, where the files its
	// uploads name are.
	elsewhere bool
	// readBudget is the bytes the pane may read now, as of readAt.
	readBudget float64
	readAt     time.Time
}

// kittyReplayLogs is every pane's log, for the bound on all of them.
var kittyReplayLogs struct {
	mu    sync.Mutex
	logs  map[*kittyReplayLog]struct{}
	bytes int
	seq   uint64
}

// kittyReplayPos is where the cursor is when a command arrives, and first
// the number of the oldest row the scrollback still holds.
type kittyReplayPos struct {
	alt   bool
	row   int64
	col   int
	first int64
}

// note keeps cmd, whose APC body is body. body is the parser's buffer, and
// is copied when it is kept.
func (l *kittyReplayLog) note(cmd *vt.KittyCommand, body []byte, at kittyReplayPos) {
	if l == nil || cmd == nil || len(body) == 0 {
		return
	}
	l.mu.Lock()
	grew := l.noteLocked(cmd, body, at)
	l.mu.Unlock()
	if grew {
		trimKittyReplayLogs()
	}
}

// noteLocked is note under l.mu. It reports whether the log grew.
func (l *kittyReplayLog) noteLocked(cmd *vt.KittyCommand, body []byte, at kittyReplayPos) bool {
	if at.first > l.first {
		// Rows left the scrollback, by scrolling or by ED 3, and the images
		// on them with the rows.
		l.first = at.first
		l.drop(func(e *kittyReplayEntry) bool { return !e.alt && e.row < at.first })
	}
	if l.chunks {
		// A later chunk of an open upload, which names nothing itself.
		l.chunks = cmd.More
		if !l.chunkKeep {
			return false
		}
		return l.add(kittyReplayEntry{body: body, image: l.chunkImage, act: l.chunkAct, alt: at.alt, row: at.row, col: at.col}, nil, false)
	}
	body = byNumber(cmd, body)
	switch cmd.Action {
	case vt.KittyActionTransmit, vt.KittyActionTransmitPlace:
		keep, owned := true, false
		var spare []byte
		if cmd.ImageID != 0 {
			// A program that animates under one id uploads it again for
			// every frame, and the frame before gives its buffer to this one.
			spare = l.uploadBuffer(cmd.ImageID, at.alt)
		}
		switch cmd.Medium {
		case vt.KittyMediumSharedMemory, vt.KittyMediumTempFile:
			// The host deletes the object once it has read it, so the bytes
			// are read now and kept as a direct upload.
			body, owned = l.directUpload(cmd, body, spare), true
			keep = body != nil
		case vt.KittyMediumFile:
			// The file stays, and a client reads it again through its own
			// checks. A path on another machine means nothing here.
			keep = !l.elsewhere
		}
		if cmd.More {
			l.chunks, l.chunkKeep, l.chunkImage, l.chunkAct = true, keep, cmd.ImageID, cmd.Action
		}
		if cmd.ImageID != 0 {
			// A new upload replaces the image, and kitty takes its
			// placements down with it.
			l.dropImage(cmd.ImageID, at.alt)
		}
		if !keep {
			return false
		}
		if owned {
			spare = nil
		}
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col}, spare, owned)
	case vt.KittyActionPlace:
		if cmd.PlacementID != 0 {
			l.drop(func(e *kittyReplayEntry) bool {
				return e.act == vt.KittyActionPlace && e.alt == at.alt && e.image == cmd.ImageID && e.place == cmd.PlacementID
			})
		}
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, place: cmd.PlacementID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col}, nil, false)
	case vt.KittyActionDelete:
		switch cmd.Delete {
		case vt.KittyDeleteAll, vt.KittyDeleteAllFree, 0:
			l.dropScreen(at.alt)
			return false
		case vt.KittyDeleteByID, vt.KittyDeleteByIDFree, vt.KittyDeleteByNumber, vt.KittyDeleteByNumberFree:
			// The emulator has made an image number an id by now.
			if cmd.PlacementID == 0 && cmd.ImageID != 0 {
				l.dropImage(cmd.ImageID, at.alt)
				return false
			}
		case vt.KittyDeleteIDRange, vt.KittyDeleteIDRangeFree:
			// x and y are the first and the last id of the range.
			lo, hi := uint32(max(cmd.SourceX, 0)), uint32(max(cmd.SourceY, 0))
			l.drop(func(e *kittyReplayEntry) bool {
				return e.alt == at.alt && e.image >= lo && e.image <= hi && e.image != 0
			})
			return false
		}
		// A delete by cell, column, row or z-index is kept and replayed: the
		// daemon does not know how many cells an image covers.
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col}, nil, false)
	}
	// Queries are answered by the daemon, and animation frames are not kept.
	return false
}

// kittyReplayReadBufs holds the buffers directUpload reads into, so a pane
// that sends a preview at each move does not allocate one each time.
var kittyReplayReadBufs sync.Pool

// directUpload reads the shared memory object or temporary file a t=s or t=t
// upload names, with the checks a file read over a host link makes
// (openKittyLinkMedium), and returns the upload as a direct one: the same
// keys, t=d, and the bytes as the payload, written into spare when it has
// room. It returns nil when the object cannot be read, is too large to keep,
// or the pane is over its read budget. It never deletes the object: that is
// the reader's that draws it.
func (l *kittyReplayLog) directUpload(cmd *vt.KittyCommand, body, spare []byte) []byte {
	if l.elsewhere || cmd.More {
		return nil
	}
	m, _ := openKittyLinkMedium(cmd, nil)
	if m == nil {
		return nil
	}
	defer m.release(false)
	if int(m.n) > kittyReplayPaneBytes/4*3 || !l.spend(m.n) {
		return nil
	}
	buf, _ := kittyReplayReadBufs.Get().(*[]byte)
	if buf == nil {
		buf = new([]byte)
	}
	defer kittyReplayReadBufs.Put(buf)
	if cap(*buf) < int(m.n) {
		*buf = make([]byte, m.n)
	}
	data := (*buf)[:m.n]
	if _, err := io.ReadFull(m.f, data); err != nil {
		return nil
	}
	size := len(body) + 8 + base64.StdEncoding.EncodedLen(len(data))
	out := spare[:0]
	if cap(out) < size {
		out = make([]byte, 0, size)
	}
	out = appendKittyKeys(out, body, "tSO", "t=d")
	return base64.StdEncoding.AppendEncode(out, data)
}

// appendKittyKeys appends to dst the control keys of the APC body body,
// without the keys named in drop, then add, then the ';' before a payload.
// The payload is left for the caller.
func appendKittyKeys(dst, body []byte, drop, add string) []byte {
	ctrl, _, _ := bytes.Cut(body[1:], []byte{';'})
	dst = append(dst, 'G')
	for kv := range bytes.SplitSeq(ctrl, []byte{','}) {
		if len(kv) < 2 || kv[1] != '=' || strings.IndexByte(drop, kv[0]) >= 0 {
			continue
		}
		dst = append(append(dst, kv...), ',')
	}
	return append(append(dst, add...), ';')
}

// byNumber is body with the image number the guest gave (I=) replaced by the
// id the daemon's emulator gave it, which cmd carries. A client that ran I=
// again would give the number an id of its own, and every id after it would
// differ from the ones the daemon told the guest. body is returned as it is
// when it names no number.
func byNumber(cmd *vt.KittyCommand, body []byte) []byte {
	if cmd.ImageNumber == 0 || cmd.ImageID == 0 {
		return body
	}
	_, payload, _ := bytes.Cut(body, []byte{';'})
	out := appendKittyKeys(make([]byte, 0, len(body)+16), body, "iI", "i="+strconv.FormatUint(uint64(cmd.ImageID), 10))
	return append(out, payload...)
}

// spend takes n bytes from the pane's read budget, and reports whether there
// were that many. The caller holds l.mu.
func (l *kittyReplayLog) spend(n int64) bool {
	now := time.Now()
	if l.readAt.IsZero() {
		l.readBudget = kittyReplayReadBurst
	} else {
		l.readBudget = min(l.readBudget+now.Sub(l.readAt).Seconds()*kittyReplayReadRate, kittyReplayReadBurst)
	}
	l.readAt = now
	if float64(n) > l.readBudget {
		return false
	}
	l.readBudget -= float64(n)
	return true
}

// uploadBuffer is the body of the kept upload of image id on one screen, for
// the next upload of the image to reuse, or nil. The caller holds l.mu.
func (l *kittyReplayLog) uploadBuffer(id uint32, alt bool) []byte {
	for _, e := range l.entries {
		if e.image == id && e.alt == alt && (e.act == vt.KittyActionTransmit || e.act == vt.KittyActionTransmitPlace) {
			return e.body
		}
	}
	return nil
}

// add appends e, copying its body into spare when it has room, and not at
// all when owned says the body is the log's already. The caller holds l.mu.
func (l *kittyReplayLog) add(e kittyReplayEntry, spare []byte, owned bool) bool {
	if len(e.body) > kittyReplayPaneBytes {
		// An upload too large to keep: the chunks after it go too.
		l.chunkKeep = false
		if e.image != 0 {
			l.dropImage(e.image, e.alt)
		}
		return false
	}
	switch {
	case owned:
	case cap(spare) >= len(e.body):
		e.body = append(spare[:0], e.body...)
	default:
		e.body = slices.Clone(e.body)
	}
	kittyReplayLogs.mu.Lock()
	kittyReplayLogs.seq++
	e.seq = kittyReplayLogs.seq
	if kittyReplayLogs.logs == nil {
		kittyReplayLogs.logs = make(map[*kittyReplayLog]struct{})
	}
	kittyReplayLogs.logs[l] = struct{}{}
	kittyReplayLogs.bytes += len(e.body)
	kittyReplayLogs.mu.Unlock()
	l.entries = append(l.entries, e)
	l.bytes += len(e.body)
	for l.bytes > kittyReplayPaneBytes && len(l.entries) > 0 {
		l.dropFirst()
	}
	return true
}

// dropFirst drops the oldest entry. The caller holds l.mu.
func (l *kittyReplayLog) dropFirst() {
	n := len(l.entries[0].body)
	l.entries[0] = kittyReplayEntry{}
	l.entries = l.entries[1:]
	l.bytes -= n
	kittyReplayLogs.mu.Lock()
	kittyReplayLogs.bytes -= n
	kittyReplayLogs.mu.Unlock()
}

// drop removes the entries match accepts. The caller holds l.mu.
func (l *kittyReplayLog) drop(match func(*kittyReplayEntry) bool) {
	freed := 0
	l.entries = slices.DeleteFunc(l.entries, func(e kittyReplayEntry) bool {
		if match(&e) {
			freed += len(e.body)
			return true
		}
		return false
	})
	if freed == 0 {
		return
	}
	l.bytes -= freed
	kittyReplayLogs.mu.Lock()
	kittyReplayLogs.bytes -= freed
	kittyReplayLogs.mu.Unlock()
}

// dropImage removes the commands of one named image on one screen.
func (l *kittyReplayLog) dropImage(id uint32, alt bool) {
	l.drop(func(e *kittyReplayEntry) bool { return e.image == id && e.alt == alt })
}

// dropScreen removes the commands of one screen.
func (l *kittyReplayLog) dropScreen(alt bool) {
	l.drop(func(e *kittyReplayEntry) bool { return e.alt == alt })
}

// clearScreen is dropScreen for a screen clear or a change of screen.
func (l *kittyReplayLog) clearScreen(alt bool) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.dropScreen(alt)
	l.mu.Unlock()
}

// close drops every entry, for a pane that is gone.
func (l *kittyReplayLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.drop(func(*kittyReplayEntry) bool { return true })
	l.chunks = false
	l.mu.Unlock()
	kittyReplayLogs.mu.Lock()
	delete(kittyReplayLogs.logs, l)
	kittyReplayLogs.mu.Unlock()
}

// replay is the commands a client restoring the pane runs again. alt is the
// screen the snapshot shows, top the row its screen starts at (scrollback
// base plus scrollback length) and first the oldest row the scrollback
// still holds. A command of the other screen, or on a row the scrollback
// dropped, is left out, and the log forgets it.
func (l *kittyReplayLog) replay(alt bool, top, first int64) []KittyReplay {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !alt {
		// The alternate screen is gone, and so are its images.
		l.dropScreen(true)
		l.drop(func(e *kittyReplayEntry) bool { return e.row < first })
	}
	if len(l.entries) == 0 {
		return nil
	}
	out := make([]KittyReplay, 0, len(l.entries))
	for _, e := range l.entries {
		if e.alt != alt {
			continue
		}
		row := int(e.row)
		if !alt {
			row = int(e.row - top)
		}
		// A copy: the reply is encoded after the lock is let go, and the
		// next upload of the image reuses the buffer.
		out = append(out, KittyReplay{Body: slices.Clone(e.body), Row: row, Col: e.col})
	}
	return out
}

// trimKittyReplayLogs drops the oldest commands of all panes until they fit
// kittyReplayTotalBytes. It takes each log's lock on its own, after the
// registry's, and never holds two logs at once.
func trimKittyReplayLogs() {
	for {
		kittyReplayLogs.mu.Lock()
		if kittyReplayLogs.bytes <= kittyReplayTotalBytes {
			kittyReplayLogs.mu.Unlock()
			return
		}
		logs := make([]*kittyReplayLog, 0, len(kittyReplayLogs.logs))
		for l := range kittyReplayLogs.logs {
			logs = append(logs, l)
		}
		kittyReplayLogs.mu.Unlock()
		var oldest *kittyReplayLog
		var oldestSeq uint64
		for _, l := range logs {
			l.mu.Lock()
			if len(l.entries) > 0 && (oldest == nil || l.entries[0].seq < oldestSeq) {
				oldest, oldestSeq = l, l.entries[0].seq
			}
			l.mu.Unlock()
		}
		if oldest == nil {
			return
		}
		oldest.mu.Lock()
		if len(oldest.entries) > 0 {
			oldest.dropFirst()
		}
		oldest.mu.Unlock()
	}
}

// kittyReplayPosOf is where t's cursor is, as the log counts rows.
func kittyReplayPosOf(t vt.Terminal) kittyReplayPos {
	c := t.CursorPosition()
	if t.IsAltScreen() {
		return kittyReplayPos{alt: true, row: int64(c.Y), col: c.X}
	}
	base, _ := t.ScrollbackBase()
	return kittyReplayPos{row: base + int64(t.ScrollbackLen()) + int64(c.Y), col: c.X, first: base} //tuios:allow-history the log numbers rows as the scrollback does
}

// kittyReplayLocked is the pane's kitty graphics commands, for a client that
// restores the pane from the snapshot taken under the same hold. The caller
// holds terminalMu.
func (p *PTY) kittyReplayLocked() []KittyReplay {
	t := p.terminal
	if t == nil {
		return nil
	}
	alt := t.IsAltScreen()
	base, _ := t.ScrollbackBase()
	top := base + int64(t.ScrollbackLen()) //tuios:allow-history the log numbers rows as the scrollback does
	return p.kittyReplay.replay(alt, top, base)
}

// setElsewhere says whether the pane runs on another machine.
func (l *kittyReplayLog) setElsewhere(on bool) {
	l.mu.Lock()
	l.elsewhere = on
	l.mu.Unlock()
}
