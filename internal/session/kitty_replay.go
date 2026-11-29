package session

import (
	"slices"
	"sync"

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
//     keeps one frame.
//   - A delete of an image or of everything takes the commands it deletes out
//     of the log. Other deletes are kept and replayed.
//   - A screen clear drops the commands of that screen, and leaving or
//     entering the alternate screen drops the alternate screen's commands.
//   - A command whose row left the scrollback is dropped when a client asks.
//
// Uploads that name a file or a shared memory object are not kept: the object
// may be gone by the time a client asks, and a file is read again only through
// the checks the client makes as it is sent. Animation frames are not kept
// either: the client gets the image as it was uploaded.
//
// Nothing runs while a pane is idle. Each command costs one copy of its bytes,
// bounded by kittyReplayPaneBytes per pane and kittyReplayTotalBytes for the
// daemon. Past either bound the oldest commands go first.

const (
	// kittyReplayPaneBytes bounds the commands one pane keeps.
	kittyReplayPaneBytes = 16 << 20
	// kittyReplayTotalBytes bounds the commands every pane of the daemon
	// keeps together.
	kittyReplayTotalBytes = 64 << 20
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
}

// kittyReplayLogs is every pane's log, for the bound on all of them.
var kittyReplayLogs struct {
	mu    sync.Mutex
	logs  map[*kittyReplayLog]struct{}
	bytes int
	seq   uint64
}

// kittyReplayPos is where the cursor is when a command arrives.
type kittyReplayPos struct {
	alt bool
	row int64
	col int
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
	if l.chunks {
		// A later chunk of an open upload, which names nothing itself.
		l.chunks = cmd.More
		if !l.chunkKeep {
			return false
		}
		return l.add(kittyReplayEntry{body: body, image: l.chunkImage, act: l.chunkAct, alt: at.alt, row: at.row, col: at.col}, nil)
	}
	switch cmd.Action {
	case vt.KittyActionTransmit, vt.KittyActionTransmitPlace:
		keep := !cmd.Medium.IsFile()
		if cmd.More {
			l.chunks, l.chunkKeep, l.chunkImage, l.chunkAct = true, keep, cmd.ImageID, cmd.Action
		}
		var spare []byte
		if cmd.ImageID != 0 {
			// A new upload replaces the image, and kitty takes its
			// placements down with it. A program that animates under one id
			// uploads it again for every frame, and the frame before gives
			// its buffer to this one.
			spare = l.uploadBuffer(cmd.ImageID, at.alt)
			l.dropImage(cmd.ImageID, at.alt)
		}
		if !keep {
			return false
		}
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col}, spare)
	case vt.KittyActionPlace:
		if cmd.PlacementID != 0 {
			l.drop(func(e *kittyReplayEntry) bool {
				return e.act == vt.KittyActionPlace && e.alt == at.alt && e.image == cmd.ImageID && e.place == cmd.PlacementID
			})
		}
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, place: cmd.PlacementID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col}, nil)
	case vt.KittyActionDelete:
		switch cmd.Delete {
		case vt.KittyDeleteAll, vt.KittyDeleteAllFree, 0:
			l.dropScreen(at.alt)
			return false
		case vt.KittyDeleteByID, vt.KittyDeleteByIDFree:
			if cmd.PlacementID == 0 && cmd.ImageID != 0 {
				l.dropImage(cmd.ImageID, at.alt)
				return false
			}
		}
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col}, nil)
	}
	// Queries are answered by the daemon, and animation frames are not kept.
	return false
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

// add appends e, copying its body, into spare when it has room. The caller
// holds l.mu.
func (l *kittyReplayLog) add(e kittyReplayEntry, spare []byte) bool {
	if len(e.body) > kittyReplayPaneBytes {
		// An upload too large to keep: the chunks after it go too.
		l.chunkKeep = false
		if e.image != 0 {
			l.dropImage(e.image, e.alt)
		}
		return false
	}
	if cap(spare) >= len(e.body) {
		e.body = append(spare[:0], e.body...)
	} else {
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
	return kittyReplayPos{row: base + int64(t.ScrollbackLen()) + int64(c.Y), col: c.X} //tuios:allow-history the log numbers rows as the scrollback does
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
