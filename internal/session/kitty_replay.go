package session

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

const (
	kittyReplayPaneBytes  = 12 << 20
	kittyReplayTotalBytes = 64 << 20
	kittyReplayReadRate   = 16 << 20
	kittyReplayReadBurst  = 32 << 20
	maxKittyReplayBoxes   = 1024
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
	body        []byte
	image       uint32
	place       uint32
	cover       string
	act         vt.KittyGraphicsAction
	placeholder bool
	sixel       uint32
	alt         bool
	row         int64
	col         int
	seq         uint64
}

type kittyReplayLog struct {
	kept              atomic.Bool
	mu                sync.Mutex
	closed            bool
	entries           []kittyReplayEntry
	bytes             int
	chunks, chunkKeep bool
	chunkImage        uint32
	chunkAct          vt.KittyGraphicsAction
	chunkCover        string
	first             int64
	boxes             map[[2]uint32][2]int
	sixelID           uint32
	sixels            int
	marked            bool
	elsewhere         bool
	pics              []*viewerPicture
	reads             rateBudget
	inflate           rateBudget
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
		return e.placeholder && e.alt == at.alt && e.image == cmd.ImageID && e.place == cmd.PlacementID
	})
	body := fmt.Appendf(nil, "Ga=p,i=%d,C=1,q=2", cmd.ImageID)
	if cmd.PlacementID != 0 {
		body = fmt.Appendf(body, ",p=%d", cmd.PlacementID)
	}
	if box, ok := l.boxes[[2]uint32{cmd.ImageID, cmd.PlacementID}]; ok {
		body = fmt.Appendf(body, ",c=%d,r=%d", box[0], box[1])
	}
	return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, place: cmd.PlacementID, act: vt.KittyActionPlace, placeholder: true, alt: at.alt, row: at.row, col: at.col}, nil, true)
}

func (l *kittyReplayLog) noteBox(cmd *vt.KittyCommand) {
	if !cmd.Virtual || cmd.ImageID == 0 || cmd.Columns <= 0 || cmd.Rows <= 0 {
		return
	}
	if l.boxes == nil || len(l.boxes) >= maxKittyReplayBoxes {
		l.boxes = make(map[[2]uint32][2]int)
	}
	l.boxes[[2]uint32{cmd.ImageID, cmd.PlacementID}] = [2]int{cmd.Columns, cmd.Rows}
}

func (l *kittyReplayLog) noteLocked(cmd *vt.KittyCommand, body []byte, at kittyReplayPos) bool {
	if at.first > l.first {
		l.first = at.first
		l.drop(func(e *kittyReplayEntry) bool { return !e.alt && e.row < at.first })
	}
	if l.chunks {
		l.chunks = cmd.More
		if !l.chunkKeep {
			return false
		}
		return l.add(kittyReplayEntry{body: body, image: l.chunkImage, act: l.chunkAct, alt: at.alt, row: at.row, col: at.col, cover: l.chunkCover}, nil, false)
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
			l.chunks, l.chunkKeep, l.chunkImage, l.chunkAct = true, keep, cmd.ImageID, cmd.Action
			l.chunkCover = cover
		}
		if cmd.ImageID != 0 {
			l.dropImage(cmd.ImageID, at.alt)
		}
		if cover != "" {
			l.drop(func(e *kittyReplayEntry) bool { return e.cover == cover })
		}
		if !keep {
			return false
		}
		if owned {
			spare = nil
		}
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col, cover: cover}, spare, owned)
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
			if cmd.PlacementID == 0 && cmd.ImageID != 0 {
				l.dropImage(cmd.ImageID, at.alt)
				return false
			}
		case vt.KittyDeleteIDRange, vt.KittyDeleteIDRangeFree:
			lo, hi := uint32(max(cmd.SourceX, 0)), uint32(max(cmd.SourceY, 0))
			l.drop(func(e *kittyReplayEntry) bool {
				return e.alt == at.alt && e.image >= lo && e.image <= hi && e.image != 0
			})
			return false
		}
		return l.add(kittyReplayEntry{body: body, image: cmd.ImageID, act: cmd.Action, alt: at.alt, row: at.row, col: at.col}, nil, false)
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
	for _, e := range l.entries {
		if e.image == id && e.alt == alt && (e.act == vt.KittyActionTransmit || e.act == vt.KittyActionTransmitPlace) {
			return e.body
		}
	}
	return nil
}

func (l *kittyReplayLog) add(e kittyReplayEntry, spare []byte, owned bool) bool {
	if l.closed {
		return false
	}
	if len(e.body) > kittyReplayPaneBytes {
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
	l.kept.Store(true)
	l.bytes += len(e.body)
	for l.bytes > kittyReplayPaneBytes && len(l.entries) > 0 {
		l.dropFirst()
	}
	return true
}

func (l *kittyReplayLog) dropFirst() {
	if l.entries[0].sixel != 0 {
		l.sixels--
	}
	n := len(l.entries[0].body)
	l.entries[0] = kittyReplayEntry{}
	l.entries = l.entries[1:]
	l.bytes -= n
	kittyReplayLogs.mu.Lock()
	kittyReplayLogs.bytes -= n
	kittyReplayLogs.mu.Unlock()
}

func (l *kittyReplayLog) drop(match func(*kittyReplayEntry) bool) {
	freed := 0
	l.entries = sortx.DeleteFunc(l.entries, func(e kittyReplayEntry) bool {
		if match(&e) {
			freed += len(e.body)
			if e.sixel != 0 {
				l.sixels--
			}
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

func (l *kittyReplayLog) dropImage(id uint32, alt bool) {
	l.drop(func(e *kittyReplayEntry) bool { return e.image == id && e.alt == alt })
}

func (l *kittyReplayLog) dropScreen(alt bool) {
	l.drop(func(e *kittyReplayEntry) bool { return e.alt == alt })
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
	l.chunks = false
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
		l.drop(func(e *kittyReplayEntry) bool { return e.row < first })
	}
	if len(l.entries) == 0 {
		return nil
	}
	out := make([]KittyReplay, 0, len(l.entries))
	for _, e := range l.entries {
		if e.alt != alt || e.sixel != 0 {
			continue
		}
		row := int(e.row)
		if !alt {
			row = int(e.row - top)
		}
		out = append(out, KittyReplay{Body: slices.Clone(e.body), Row: row, Col: e.col})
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
		row := int(e.row - top)
		return row, e.alt == alt && e.sixel == 0 && row >= y && row < area.Max.Y &&
			e.col >= area.Min.X && e.col < area.Max.X
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop(func(e *kittyReplayEntry) bool {
		row, ok := moved(e)
		return ok && e.act == vt.KittyActionPlace && (row+n >= area.Max.Y || row < y-n)
	})
	for i := range l.entries {
		if _, ok := moved(&l.entries[i]); ok {
			l.entries[i].row += int64(n)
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
	if at.first > l.first {
		l.first = at.first
		l.drop(func(e *kittyReplayEntry) bool { return !e.alt && e.row < at.first })
	}
	n := len(cmd.RawSequence)
	if n > kittyReplayPaneBytes || !l.spend(int64(n)) {
		return 0
	}
	used := make(map[uint32]bool, l.sixels)
	for _, e := range l.entries {
		if e.sixel != 0 {
			used[e.sixel] = true
		}
	}
	var id uint32
	for range vt.SixelMaxID {
		l.sixelID = l.sixelID%vt.SixelMaxID + 1
		if !used[l.sixelID] {
			id = l.sixelID
			break
		}
	}
	if id == 0 {
		return 0
	}
	if !l.add(kittyReplayEntry{body: cmd.RawSequence, sixel: id, alt: at.alt, row: at.row, col: at.col}, nil, true) {
		return 0
	}
	l.sixels++
	l.marked = true
	return id
}

func (l *kittyReplayLog) markedSixels() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.marked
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
	l.drop(func(e *kittyReplayEntry) bool { return e.sixel != 0 && !shown[e.sixel] })
	var out []SixelReplay
	for _, e := range l.entries {
		if e.sixel != 0 {
			out = append(out, SixelReplay{ID: e.sixel, Data: slices.Clone(e.body)})
		}
	}
	return out
}

func (p *PTY) sixelReplayLocked() []SixelReplay {
	t := p.terminal
	if t == nil || !p.kittyReplay.hasSixels() {
		return nil
	}
	shown := map[uint32]bool{}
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
	return p.kittyReplay.sixelReplay(shown)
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
