package session

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

const (
	kittyReplayPaneBytes  = 12 << 20
	kittyReplayTotalBytes = 64 << 20
	kittyReplayReadRate   = 16 << 20
	kittyReplayReadBurst  = 32 << 20
	maxKittyReplayBoxes   = 1024
	kittyReplayMoveStart  = 64
)

// SixelReplay is one sixel image a client registers again when it restores a
// pane. Its cells come back with the snapshot as marker cells that name ID.
type SixelReplay struct {
	// ID is the id the daemon gave the image, which the snapshot's marker
	// cells carry.
	ID uint32 `json:"id"`
	// Data is the DCS payload: the parameters, the q and the sixel data.
	Data []byte `json:"data"`
}

// KittyPlaceholderPlace is the placement id of a picture that a program prints
// as placeholder cells without a placement id of their own.
const KittyPlaceholderPlace uint32 = 0xFFFFFFFE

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

type kittyReplayEntry struct {
	Body        []byte
	Image       uint32
	Place       uint32
	Cover       string
	Act         vt.KittyGraphicsAction
	Placeholder bool
	Sixel       uint32
	Alt         bool
	Row         int64
	Col         int
	seq         uint64
}

type kittyReplayRecord struct {
	Entries           []kittyReplayEntry
	Chunks, ChunkKeep bool
	ChunkImage        uint32
	ChunkAct          vt.KittyGraphicsAction
	ChunkCover        string
	First             int64
	Boxes             map[uint64][2]int
	SixelID           uint32
	Marked            bool
}

type kittyReplayLog struct {
	kept atomic.Bool
	mu   sync.Mutex
	kittyReplayRecord
	closed    bool
	bytes     int
	sixels    int
	elsewhere bool
	pics      []*viewerPicture
	reads     rateBudget
	inflate   rateBudget
}

func (l *kittyReplayLog) handoffState() kittyReplayRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.kittyReplayRecord
	r.Entries, r.Boxes = slices.Clone(r.Entries), maps.Clone(r.Boxes)
	return r
}

func (l *kittyReplayLog) restore(r kittyReplayRecord) {
	l.mu.Lock()
	entries := r.Entries
	r.Entries = nil
	l.kittyReplayRecord = r
	for _, e := range entries {
		if e.Sixel != 0 {
			l.sixels++
		}
		l.add(e, nil, true)
	}
	l.mu.Unlock()
	trimKittyReplayLogs()
}

var kittyReplayLogs struct {
	mu    sync.Mutex
	logs  map[*kittyReplayLog]struct{}
	bytes int
	seq   uint64
}

type kittyReplayPos struct {
	alt   bool
	row   int64
	col   int
	first int64
}

func (l *kittyReplayLog) note(cmd *vt.KittyCommand, body []byte, at kittyReplayPos) {
	if l == nil || cmd == nil || (len(body) == 0 && !cmd.Placeholder) {
		return
	}
	l.mu.Lock()
	var grew bool
	if cmd.Placeholder {
		grew = l.notePlaceholderLocked(cmd, at)
	} else {
		grew = l.noteLocked(cmd, body, at)
	}
	l.mu.Unlock()
	if grew {
		trimKittyReplayLogs()
	}
}

func (l *kittyReplayLog) notePlaceholderLocked(cmd *vt.KittyCommand, at kittyReplayPos) bool {
	if cmd.ImageID == 0 {
		return false
	}
	l.drop(func(e *kittyReplayEntry) bool {
		return e.Placeholder && e.Alt == at.alt && e.Image == cmd.ImageID && e.Place == cmd.PlacementID
	})
	place := cmp.Or(cmd.PlacementID, KittyPlaceholderPlace)
	body := fmt.Appendf(nil, "Ga=p,i=%d,C=1,q=2,p=%d", cmd.ImageID, place)
	if box, ok := l.Boxes[kittyBoxKey(cmd)]; ok {
		body = fmt.Appendf(body, ",c=%d,r=%d", box[0], box[1])
	}
	return l.add(kittyReplayEntry{Body: body, Image: cmd.ImageID, Place: cmd.PlacementID, Act: vt.KittyActionPlace, Placeholder: true, Alt: at.alt, Row: at.row, Col: at.col}, nil, true)
}

func kittyBoxKey(cmd *vt.KittyCommand) uint64 {
	return uint64(cmd.ImageID)<<32 | uint64(cmd.PlacementID)
}

func (l *kittyReplayLog) noteBox(cmd *vt.KittyCommand) {
	if !cmd.Virtual || cmd.ImageID == 0 || cmd.Columns <= 0 || cmd.Rows <= 0 {
		return
	}
	if l.Boxes == nil || len(l.Boxes) >= maxKittyReplayBoxes {
		l.Boxes = make(map[uint64][2]int)
	}
	l.Boxes[kittyBoxKey(cmd)] = [2]int{cmd.Columns, cmd.Rows}
}

func (l *kittyReplayLog) noteLocked(cmd *vt.KittyCommand, body []byte, at kittyReplayPos) bool {
	if at.first > l.First {
		l.First = at.first
		l.drop(func(e *kittyReplayEntry) bool { return !e.Alt && e.Row < at.first })
	}
	if l.Chunks {
		l.Chunks = cmd.More
		if !l.ChunkKeep {
			return false
		}
		return l.add(kittyReplayEntry{Body: body, Image: l.ChunkImage, Act: l.ChunkAct, Alt: at.alt, Row: at.row, Col: at.col, Cover: l.ChunkCover}, nil, false)
	}
	body = byNumber(cmd, body)
	l.noteBox(cmd)
	switch cmd.Action {
	case vt.KittyActionTransmit, vt.KittyActionTransmitPlace:
		keep, owned := true, false
		var spare []byte
		if cmd.ImageID != 0 {
			spare = l.uploadBuffer(cmd.ImageID, at.alt)
		}
		switch cmd.Medium {
		case vt.KittyMediumSharedMemory, vt.KittyMediumTempFile:
			body, owned = l.directUpload(cmd, body, spare), true
			keep = body != nil
		case vt.KittyMediumFile:
			keep = !l.elsewhere
		}
		cover := coverKey(cmd, body, at)
		if cmd.More {
			l.Chunks, l.ChunkKeep, l.ChunkImage, l.ChunkAct = true, keep, cmd.ImageID, cmd.Action
			l.ChunkCover = cover
		}
		if cmd.ImageID != 0 {
			l.dropImage(cmd.ImageID, at.alt)
		}
		if cover != "" {
			l.drop(func(e *kittyReplayEntry) bool { return e.Cover == cover })
		}
		if !keep {
			return false
		}
		if owned {
			spare = nil
		}
		return l.add(kittyReplayEntry{Body: body, Image: cmd.ImageID, Act: cmd.Action, Alt: at.alt, Row: at.row, Col: at.col, Cover: cover}, spare, owned)
	case vt.KittyActionPlace:
		if cmd.PlacementID != 0 {
			l.drop(func(e *kittyReplayEntry) bool {
				return e.Act == vt.KittyActionPlace && e.Alt == at.alt && e.Image == cmd.ImageID && e.Place == cmd.PlacementID
			})
		}
		return l.add(kittyReplayEntry{Body: body, Image: cmd.ImageID, Place: cmd.PlacementID, Act: cmd.Action, Alt: at.alt, Row: at.row, Col: at.col}, nil, false)
	case vt.KittyActionDelete:
		switch cmd.Delete {
		case vt.KittyDeleteAll, vt.KittyDeleteAllFree, 0:
			l.dropScreen(at.alt)
			return false
		case vt.KittyDeleteByID, vt.KittyDeleteByIDFree, vt.KittyDeleteByNumber, vt.KittyDeleteByNumberFree:
			if cmd.PlacementID == 0 && cmd.ImageID != 0 {
				l.dropImage(cmd.ImageID, at.alt)
				return false
			}
		case vt.KittyDeleteIDRange, vt.KittyDeleteIDRangeFree:
			lo, hi := uint32(max(cmd.SourceX, 0)), uint32(max(cmd.SourceY, 0))
			l.drop(func(e *kittyReplayEntry) bool {
				return e.Alt == at.alt && e.Image >= lo && e.Image <= hi && e.Image != 0
			})
			return false
		}
		return l.add(kittyReplayEntry{Body: body, Image: cmd.ImageID, Act: cmd.Action, Alt: at.alt, Row: at.row, Col: at.col}, nil, false)
	}
	return false
}

func coverKey(cmd *vt.KittyCommand, body []byte, at kittyReplayPos) string {
	if cmd.ImageID != 0 || cmd.ImageNumber != 0 || cmd.Format != vt.KittyFormatRGB ||
		cmd.CursorMove != 1 || cmd.Medium != vt.KittyMediumDirect || cmd.Virtual {
		return ""
	}
	keys, _, _ := bytes.Cut(body, []byte(";"))
	return fmt.Sprintf("%t:%d:%d:%s", at.alt, at.row, at.col, keys)
}

var kittyReplayReadBufs sync.Pool

func (l *kittyReplayLog) directUpload(cmd *vt.KittyCommand, body, spare []byte) []byte {
	if l.elsewhere || cmd.More {
		return nil
	}
	if data := l.handedUpload(cmd); data != nil {
		if len(data) > kittyReplayPaneBytes || !l.spend(int64(len(data))) {
			return nil
		}
		return append(appendKittyKeys(spare[:0], body, "tSO", "t=d"), data...)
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
	if n := insideOf(cmd, data); n > maxPictureInside || !l.inflate.spend(n, pictureInflateRate, pictureInflateBurst) {
		return nil
	}
	if data = pictureIn(cmd, data); data == nil {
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

func (l *kittyReplayLog) handedUpload(cmd *vt.KittyCommand) []byte {
	for i, v := range l.pics {
		if v.cmd.Medium != cmd.Medium || v.cmd.FilePath != cmd.FilePath {
			continue
		}
		l.pics = l.pics[i+1:]
		v.mu.Lock()
		defer v.mu.Unlock()
		_, data, _ := bytes.Cut(v.out, []byte{';'})
		return bytes.TrimSuffix(data, []byte("\x1b\\"))
	}
	return nil
}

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

func byNumber(cmd *vt.KittyCommand, body []byte) []byte {
	if cmd.ImageNumber == 0 || cmd.ImageID == 0 {
		return body
	}
	_, payload, _ := bytes.Cut(body, []byte{';'})
	out := appendKittyKeys(make([]byte, 0, len(body)+16), body, "iI", "i="+strconv.FormatUint(uint64(cmd.ImageID), 10))
	return append(out, payload...)
}

func (l *kittyReplayLog) spend(n int64) bool {
	return l.reads.spend(n, kittyReplayReadRate, kittyReplayReadBurst)
}

func (l *kittyReplayLog) uploadBuffer(id uint32, alt bool) []byte {
	for _, e := range l.Entries {
		if e.Image == id && e.Alt == alt && (e.Act == vt.KittyActionTransmit || e.Act == vt.KittyActionTransmitPlace) {
			return e.Body
		}
	}
	return nil
}

func (l *kittyReplayLog) add(e kittyReplayEntry, spare []byte, owned bool) bool {
	if l.closed {
		return false
	}
	if len(e.Body) > kittyReplayPaneBytes {
		l.ChunkKeep = false
		if e.Image != 0 {
			l.dropImage(e.Image, e.Alt)
		}
		return false
	}
	switch {
	case owned:
	case cap(spare) >= len(e.Body):
		e.Body = append(spare[:0], e.Body...)
	default:
		e.Body = slices.Clone(e.Body)
	}
	kittyReplayLogs.mu.Lock()
	kittyReplayLogs.seq++
	e.seq = kittyReplayLogs.seq
	if kittyReplayLogs.logs == nil {
		kittyReplayLogs.logs = make(map[*kittyReplayLog]struct{})
	}
	kittyReplayLogs.logs[l] = struct{}{}
	kittyReplayLogs.bytes += len(e.Body)
	kittyReplayLogs.mu.Unlock()
	l.Entries = append(l.Entries, e)
	l.kept.Store(true)
	l.bytes += len(e.Body)
	for l.bytes > kittyReplayPaneBytes && len(l.Entries) > 0 {
		l.dropFirst()
	}
	return true
}

func (l *kittyReplayLog) dropFirst() {
	if l.Entries[0].Sixel != 0 {
		l.sixels--
	}
	n := len(l.Entries[0].Body)
	l.Entries[0] = kittyReplayEntry{}
	l.Entries = l.Entries[1:]
	l.bytes -= n
	kittyReplayLogs.mu.Lock()
	kittyReplayLogs.bytes -= n
	kittyReplayLogs.mu.Unlock()
}

func (l *kittyReplayLog) drop(match func(*kittyReplayEntry) bool) {
	freed := 0
	matched := func(e *kittyReplayEntry) bool {
		if !match(e) {
			return false
		}
		freed += len(e.Body)
		if e.Sixel != 0 {
			l.sixels--
		}
		return true
	}
	entries, head, n := l.Entries, 0, 0
	for head < len(entries) && matched(&entries[head]) {
		head++
	}
	if len(entries)-head >= kittyReplayMoveStart {
		clear(entries[:head])
		entries, head = entries[head:], 0
	}
	for i := head; i < len(entries); i++ {
		if matched(&entries[i]) {
			continue
		}
		if n != i {
			entries[n] = entries[i]
		}
		n++
	}
	clear(entries[n:])
	l.Entries = entries[:n]
	if freed == 0 {
		return
	}
	l.bytes -= freed
	kittyReplayLogs.mu.Lock()
	kittyReplayLogs.bytes -= freed
	kittyReplayLogs.mu.Unlock()
}

func (l *kittyReplayLog) dropImage(id uint32, alt bool) {
	l.drop(func(e *kittyReplayEntry) bool { return e.Image == id && e.Alt == alt })
}

func (l *kittyReplayLog) dropScreen(alt bool) {
	l.drop(func(e *kittyReplayEntry) bool { return e.Alt == alt })
}

func (l *kittyReplayLog) clearScreen(alt bool) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.dropScreen(alt)
	l.mu.Unlock()
}

func (l *kittyReplayLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.closed = true
	l.drop(func(*kittyReplayEntry) bool { return true })
	l.Chunks = false
	l.mu.Unlock()
	kittyReplayLogs.mu.Lock()
	delete(kittyReplayLogs.logs, l)
	kittyReplayLogs.mu.Unlock()
}

func (l *kittyReplayLog) replay(alt bool, top, first int64) []KittyReplay {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !alt {
		l.dropScreen(true)
		l.drop(func(e *kittyReplayEntry) bool { return e.Row < first })
	}
	if len(l.Entries) == 0 {
		return nil
	}
	out := make([]KittyReplay, 0, len(l.Entries))
	for _, e := range l.Entries {
		if e.Alt != alt || e.Sixel != 0 {
			continue
		}
		row := int(e.Row)
		if !alt {
			row = int(e.Row - top)
		}
		out = append(out, KittyReplay{Body: slices.Clone(e.Body), Row: row, Col: e.Col})
	}
	return out
}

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
			if len(l.Entries) > 0 && (oldest == nil || l.Entries[0].seq < oldestSeq) {
				oldest, oldestSeq = l, l.Entries[0].seq
			}
			l.mu.Unlock()
		}
		if oldest == nil {
			return
		}
		oldest.mu.Lock()
		if len(oldest.Entries) > 0 {
			oldest.dropFirst()
		}
		oldest.mu.Unlock()
	}
}

func kittyReplayCellPos(t vt.Terminal, x, y int) kittyReplayPos {
	if t.IsAltScreen() {
		return kittyReplayPos{alt: true, row: int64(y), col: x}
	}
	base, _ := t.ScrollbackBase()
	return kittyReplayPos{row: base + int64(t.ScrollbackLen()) + int64(y), col: x, first: base} //tuios:allow-history the log numbers rows as the scrollback does
}

func kittyReplayPosOf(t vt.Terminal) kittyReplayPos {
	c := t.CursorPosition()
	if t.IsAltScreen() {
		return kittyReplayPos{alt: true, row: int64(c.Y), col: c.X}
	}
	base, _ := t.ScrollbackBase()
	return kittyReplayPos{row: base + int64(t.ScrollbackLen()) + int64(c.Y), col: c.X, first: base} //tuios:allow-history the log numbers rows as the scrollback does
}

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

func (l *kittyReplayLog) followLineShifts(t vt.Terminal) {
	if l == nil {
		return
	}
	t.SetLineShiftFunc(func(alt bool, y, n int, area uv.Rectangle) {
		if !l.kept.Load() {
			return
		}
		base, _ := t.ScrollbackBase()
		l.shiftRows(alt, base+int64(t.ScrollbackLen()), y, n, area) //tuios:allow-history the log numbers rows as the scrollback does
	})
}

func (l *kittyReplayLog) shiftRows(alt bool, top int64, y, n int, area uv.Rectangle) {
	if n == 0 {
		return
	}
	if alt {
		top = 0
	}
	moved := func(e *kittyReplayEntry) (int, bool) {
		row := int(e.Row - top)
		return row, e.Alt == alt && e.Sixel == 0 && row >= y && row < area.Max.Y &&
			e.Col >= area.Min.X && e.Col < area.Max.X
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop(func(e *kittyReplayEntry) bool {
		row, ok := moved(e)
		return ok && e.Act == vt.KittyActionPlace && (row+n >= area.Max.Y || row < y-n)
	})
	for i := range l.Entries {
		if _, ok := moved(&l.Entries[i]); ok {
			l.Entries[i].Row += int64(n)
		}
	}
}

func (l *kittyReplayLog) setElsewhere(on bool) {
	l.mu.Lock()
	l.elsewhere = on
	l.mu.Unlock()
}

func (l *kittyReplayLog) noteSixel(cmd *vt.SixelCommand, at kittyReplayPos) uint32 {
	if l == nil || cmd == nil || len(cmd.RawSequence) == 0 {
		return 0
	}
	l.mu.Lock()
	id := l.noteSixelLocked(cmd, at)
	l.mu.Unlock()
	if id != 0 {
		trimKittyReplayLogs()
	}
	return id
}

func (l *kittyReplayLog) noteSixelLocked(cmd *vt.SixelCommand, at kittyReplayPos) uint32 {
	if at.first > l.First {
		l.First = at.first
		l.drop(func(e *kittyReplayEntry) bool { return !e.Alt && e.Row < at.first })
	}
	n := len(cmd.RawSequence)
	if n > kittyReplayPaneBytes || !l.spend(int64(n)) {
		return 0
	}
	id := l.nextSixelID()
	if id == 0 {
		return 0
	}
	if !l.add(kittyReplayEntry{Body: cmd.RawSequence, Sixel: id, Alt: at.alt, Row: at.row, Col: at.col}, nil, true) {
		return 0
	}
	l.sixels++
	l.Marked = true
	return id
}

func (l *kittyReplayLog) nextSixelID() uint32 {
	next := l.SixelID%vt.SixelMaxID + 1
	taken := false
	for i := range l.Entries {
		if l.Entries[i].Sixel == next {
			taken = true
			break
		}
	}
	if !taken {
		l.SixelID = next
		return next
	}
	used := make(map[uint32]bool, l.sixels)
	for i := range l.Entries {
		used[l.Entries[i].Sixel] = true
	}
	for range vt.SixelMaxID {
		l.SixelID = l.SixelID%vt.SixelMaxID + 1
		if !used[l.SixelID] {
			return l.SixelID
		}
	}
	return 0
}

func (l *kittyReplayLog) markedSixels() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Marked
}

func (l *kittyReplayLog) hasSixels() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sixels > 0
}

func (l *kittyReplayLog) sixelReplay(shown map[uint32]bool) []SixelReplay {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sixels == 0 {
		return nil
	}
	l.drop(func(e *kittyReplayEntry) bool { return e.Sixel != 0 && !shown[e.Sixel] })
	var out []SixelReplay
	for _, e := range l.Entries {
		if e.Sixel != 0 {
			out = append(out, SixelReplay{ID: e.Sixel, Data: slices.Clone(e.Body)})
		}
	}
	return out
}

func (p *PTY) sixelReplayLocked() []SixelReplay {
	t := p.terminal
	if t == nil || !p.kittyReplay.hasSixels() {
		return nil
	}
	return p.kittyReplay.sixelReplay(sixelIDsIn(t))
}

func sixelIDsIn(t vt.Terminal) map[uint32]bool {
	shown := map[uint32]bool{}
	if s, ok := t.(interface {
		NoteImageIDs(ids map[uint32]bool)
		NoteScrollbackImageIDs(ids map[uint32]bool)
	}); ok {
		s.NoteImageIDs(shown)
		s.NoteScrollbackImageIDs(shown)
		return shown
	}
	note := func(c *uv.Cell) {
		if c != nil && vt.IsSixelMarker(c.Content) {
			if id, _, _, ok := vt.ParseSixelMarker(c.Content); ok && id != 0 {
				shown[id] = true
			}
		}
	}
	w, h := t.Width(), t.Height()
	for y := range h {
		for x := range w {
			note(t.CellAt(x, y))
			if t.IsAltScreen() {
				note(t.MainCellAt(x, y))
			}
		}
	}
	t.ScrollbackRows(0, t.ScrollbackLen(), func(_ int, line uv.Line) bool { //tuios:allow-history the kept sixel images are the ones a client can still scroll to
		for i := range line {
			note(&line[i])
		}
		return true
	})
	return shown
}

// RemapSixelMarkers gives the sixel marker cells of state the ids in ids, by
// the id they carry, and id 0, which draws blank, to a marker whose id is not
// there. A nil ids blanks every marker. A client that registers the images a
// snapshot names (SixelReplay) gives the cells its own ids with it, and a
// reader that did not ask for them gets no id that could name another image.
func RemapSixelMarkers(state *TerminalState, ids map[uint32]uint32) error {
	if state == nil {
		return nil
	}
	packed := state.Packed()
	if err := state.Unpack(); err != nil {
		return err
	}
	for _, grid := range [][][]CellState{state.Screen, state.Scrollback, state.MainScreen} {
		for _, row := range grid {
			for i := range row {
				id, r, c, ok := vt.ParseSixelMarker(row[i].Content)
				if !ok || id == 0 {
					continue
				}
				row[i].Content = vt.SixelMarker(ids[id], r, c)
			}
		}
	}
	if packed {
		state.Pack()
	}
	return nil
}
