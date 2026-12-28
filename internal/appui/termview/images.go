package termview

import (
	"image/color"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	mostPlaces = 512
	mostImages = 512
)

// Image is a part of a picture on the frame. X, Y, W and H are in cells and
// can lie outside the frame. The source is in the picture's pixels.
type Image struct {
	Picture                *Picture
	SrcX, SrcY, SrcW, SrcH float64
	X, Y, W, H             float64
	// Behind says the picture is under the text.
	Behind bool
}

type cellBox struct{ cols, rows int }

type place struct {
	image, id  uint32
	pic        *Picture
	alt        bool
	row        int64
	col        int
	sx, sy     float64
	sw, sh     float64
	dx, dy     float64
	w, h       float64
	z          int32
	incomplete bool
}

type upload struct {
	cmd  vt.KittyCommand
	data []byte
	at   *place
}

type imageRef struct {
	sixel     bool
	id, place uint32
}

type imagePiece struct {
	ref        imageRef
	row, col   int
	x, y, w, h int
}

type images struct {
	cellW, cellH int
	kitty        map[uint32]*Picture
	order        []uint32
	boxes        map[[2]uint32]cellBox
	places       []*place
	sixels       map[uint32]*Picture
	sixelOrder   []uint32
	nextSixel    uint32
	up           *upload
	replay       *replayAt
	part         []byte
	pieces       []imagePiece
	refused      string
}

type replayAt struct {
	row int64
	col int
}

func (t *Term) hookImages() {
	t.resetImages()
	t.emu.SetKittyUploadAnswers(false)
	t.emu.SetKittyFilesElsewhere(true)
	t.emu.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
	t.emu.SetKittyPassthroughFunc(func(cmd *vt.KittyCommand, _ []byte) { t.kittyCommand(cmd) })
	t.emu.SetSixelPassthroughFunc(func(cmd *vt.SixelCommand, _, _ int) uint32 { return t.addSixel(cmd, 0) })
	t.emu.KittyMainState().SetClearCallback(func() { t.clearPlaces(false) })
	t.emu.KittyAltState().SetClearCallback(func() { t.clearPlaces(true) })
	t.emu.SetLineShiftFunc(t.shiftPlaces)
	t.emu.SetReflowFunc(func(remap func(int) int) {
		for _, p := range t.img.places {
			if !p.alt {
				p.row = int64(remap(int(p.row)))
			}
		}
	})
}

func (t *Term) resetImages() {
	t.img = images{
		cellW: t.img.cellW, cellH: t.img.cellH,
		kitty: map[uint32]*Picture{}, boxes: map[[2]uint32]cellBox{}, sixels: map[uint32]*Picture{},
	}
	if t.img.cellW <= 0 || t.img.cellH <= 0 {
		t.img.cellW, t.img.cellH = vt.FallbackCellWidth, vt.FallbackCellHeight
	}
}

func (t *Term) clearPlaces(alt bool) {
	top := t.historyLocked()
	t.dropPlaces(func(p *place) bool {
		return p.alt == alt && (alt || float64(p.row)+p.dy+p.h > float64(top))
	})
}

func (t *Term) dropPlaces(match func(*place) bool) {
	t.img.places = slices.DeleteFunc(t.img.places, match)
}

func (t *Term) shiftPlaces(alt bool, y, n int, area uv.Rectangle) {
	top := int64(0)
	if !alt {
		top = t.historyLocked()
	}
	t.dropPlaces(func(p *place) bool {
		row := int(p.row - top)
		if p.alt != alt || p.col < area.Min.X || p.col >= area.Max.X || row >= area.Max.Y ||
			float64(row)+p.dy+p.h <= float64(y) || (row < y && y > area.Min.Y) {
			return false
		}
		p.row += int64(n)
		return row+n >= area.Max.Y || float64(row+n)+p.dy+p.h <= float64(area.Min.Y)
	})
}

func (t *Term) graphicsLocked(payload []byte) {
	var g daemonclient.PaneGraphics
	if jsonx.Unmarshal(payload, &g) != nil {
		return
	}
	if g.CellWidth > 0 && g.CellHeight > 0 {
		t.img.cellW, t.img.cellH = g.CellWidth, g.CellHeight
		t.emu.SetCellSize(g.CellWidth, g.CellHeight)
	}
	if len(g.Numbers) > 0 {
		var s vt.KittyGuestImagesState
		if jsonx.Unmarshal(g.Numbers, &s) == nil {
			t.emu.RestoreKittyGuestImages(&s)
		}
	}
	body := g.Kitty
	if len(g.Sixel) > 0 {
		body = g.Sixel
	}
	if len(body) == 0 {
		return
	}
	if len(t.img.part)+len(body) > pictureBytes {
		t.img.part = nil
		return
	}
	t.img.part = append(t.img.part, body...)
	if g.More {
		return
	}
	body, t.img.part = t.img.part, nil
	if len(g.Sixel) > 0 {
		t.addSixel(vt.ParseSixelCommand(body), g.ID)
		return
	}
	t.img.refused = g.Refused
	defer func() { t.img.refused, t.img.replay = "", nil }()
	at := &replayAt{row: int64(g.Row), col: g.Col}
	if !t.emu.IsAltScreen() {
		at.row += t.historyLocked()
		if at.row < t.emu.HistoryDropped() {
			at.row = -1
		}
	}
	if !g.AtCursor {
		t.img.replay = at
	}
	_, _ = t.emu.Write(slices.Concat([]byte("\x1b_"), body, []byte("\x1b\\")))
}

func (t *Term) addSixel(cmd *vt.SixelCommand, id uint32) uint32 {
	p := sixelPicture(cmd, t.notify)
	if p == nil {
		return 0
	}
	if id == 0 {
		if t.img.nextSixel == 0 {
			t.img.nextSixel = vt.SixelMaxID + 1
		}
		t.img.nextSixel--
		id = max(t.img.nextSixel, 1)
	}
	if _, ok := t.img.sixels[id]; !ok {
		t.img.sixelOrder = append(t.img.sixelOrder, id)
	}
	t.img.sixels[id] = p
	t.img.sixelOrder = trimPictures(t.img.sixels, t.img.sixelOrder, nil)
	return id
}

func trimPictures(m map[uint32]*Picture, order []uint32, dropped func(id uint32)) []uint32 {
	total := 0
	for _, p := range m {
		total += p.bytes()
	}
	for len(order) > 1 && (total > 2*pictureBytes || len(order) > mostImages) {
		id := order[0]
		order = order[1:]
		if p := m[id]; p != nil {
			total -= p.bytes()
			delete(m, id)
			if dropped != nil {
				dropped(id)
			}
		}
	}
	return order
}

func (t *Term) kittyCommand(cmd *vt.KittyCommand) {
	im := &t.img
	send := cmd.Action == vt.KittyActionTransmit || cmd.Action == vt.KittyActionTransmitPlace
	if up := im.up; up != nil {
		if send && (cmd.ImageID == 0 || cmd.ImageID == up.cmd.ImageID) {
			t.continueUpload(cmd)
			return
		}
		im.up = nil
		t.dropPlaces(func(p *place) bool { return p == up.at })
	}
	switch cmd.Action {
	case vt.KittyActionTransmit, vt.KittyActionTransmitPlace:
		up := &upload{cmd: *cmd}
		if cmd.Action == vt.KittyActionTransmitPlace && !cmd.Virtual {
			up.at = t.newPlace(cmd)
			up.at.incomplete = true
		}
		im.up = up
		t.continueUpload(cmd)
	case vt.KittyActionPlace:
		pic := im.kitty[cmd.ImageID]
		if pic == nil {
			t.reserve(cmd)
			return
		}
		key := [2]uint32{cmd.ImageID, cmd.PlacementID}
		if cmd.Virtual {
			t.setBox(cmd, pic)
			return
		}
		if box, ok := im.boxes[key]; ok && im.replay != nil && t.writePlaceholders(cmd, box) {
			return
		}
		if cmd.PlacementID != 0 {
			t.dropPlaces(func(p *place) bool { return p.image == cmd.ImageID && p.id == cmd.PlacementID })
		}
		p := t.newPlace(cmd)
		t.fill(p, cmd, pic)
	case vt.KittyActionDelete:
		t.deleteKitty(cmd)
	}
}

func (t *Term) continueUpload(cmd *vt.KittyCommand) {
	im := &t.img
	up := im.up
	if up.cmd.Medium.IsFile() || len(up.data)+len(cmd.Data) > pictureBytes {
		up.data = nil
		up.cmd.Medium = vt.KittyMediumFile
	} else {
		up.data = append(up.data, cmd.Data...)
	}
	if cmd.More {
		return
	}
	im.up = nil
	var pic *Picture
	switch {
	case im.refused != "":
		pic = t.refusedPicture(&up.cmd)
	case !up.cmd.Medium.IsFile():
		pic = kittyPicture(&up.cmd, up.data, t.notify)
	}
	id := up.cmd.ImageID
	old := im.kitty[id]
	if id != 0 {
		t.dropPlaces(func(p *place) bool { return p.image == id && p != up.at })
	}
	if pic == nil {
		t.dropPlaces(func(p *place) bool { return p == up.at })
		delete(im.kitty, id)
		return
	}
	if id != 0 {
		pic.follow(old)
		if old == nil {
			im.order = append(im.order, id)
		}
		im.kitty[id] = pic
		im.order = trimPictures(im.kitty, im.order, func(gone uint32) {
			t.dropPlaces(func(p *place) bool { return p.image == gone })
		})
	}
	if up.cmd.Virtual {
		t.setBox(&up.cmd, pic)
	}
	if up.at != nil && slices.Contains(im.places, up.at) {
		t.fill(up.at, &up.cmd, pic)
	}
}

const refusedCols = 32

func (t *Term) refusedPicture(cmd *vt.KittyCommand) *Picture {
	p := &Picture{w: cmd.Width, h: cmd.Height, refused: t.img.refused}
	if !pictureFits(p.w, p.h) {
		p.w, p.h = refusedCols*t.img.cellW, t.img.cellH
	}
	return p
}

func (t *Term) reserve(cmd *vt.KittyCommand) {
	if t.img.replay != nil || cmd.Virtual || cmd.CursorMove == 1 {
		return
	}
	rows, cols := vt.KittyPlacementCells(cmd, t.img.cellW, t.img.cellH)
	t.emu.ReserveKittyImageSpace(rows, cols)
}

func (t *Term) newPlace(cmd *vt.KittyCommand) *place {
	cur := t.emu.CursorPosition()
	p := &place{image: cmd.ImageID, id: cmd.PlacementID, alt: t.emu.IsAltScreen(), row: int64(cur.Y), col: cur.X, z: cmd.ZIndex}
	if !p.alt {
		p.row += t.historyLocked()
	}
	if r := t.img.replay; r != nil {
		p.row, p.col = r.row, r.col
	}
	rows, _ := vt.KittyPlacementCells(cmd, t.img.cellW, t.img.cellH)
	p.h = float64(rows)
	t.img.places = append(t.img.places, p)
	if n := len(t.img.places) - mostPlaces; n > 0 {
		t.img.places = slices.Delete(t.img.places, 0, n)
	}
	t.reserve(cmd)
	return p
}

func (t *Term) fill(p *place, cmd *vt.KittyCommand, pic *Picture) {
	cw, ch := float64(t.img.cellW), float64(t.img.cellH)
	pw, ph := float64(pic.w), float64(pic.h)
	p.pic, p.incomplete = pic, false
	p.sx, p.sy = min(float64(max(cmd.SourceX, 0)), pw), min(float64(max(cmd.SourceY, 0)), ph)
	p.sw, p.sh = pw-p.sx, ph-p.sy
	if cmd.SourceWidth > 0 {
		p.sw = min(p.sw, float64(cmd.SourceWidth))
	}
	if cmd.SourceHeight > 0 {
		p.sh = min(p.sh, float64(cmd.SourceHeight))
	}
	if p.sw <= 0 || p.sh <= 0 || p.row < 0 {
		t.dropPlaces(func(q *place) bool { return q == p })
		return
	}
	p.dx = float64(min(max(cmd.XOffset, 0), t.img.cellW-1)) / cw
	p.dy = float64(min(max(cmd.YOffset, 0), t.img.cellH-1)) / ch
	switch c, r := float64(cmd.Columns), float64(cmd.Rows); {
	case c > 0 && r > 0:
		p.w, p.h = c, r
	case c > 0:
		p.w, p.h = c, c*cw*p.sh/p.sw/ch
	case r > 0:
		p.w, p.h = r*ch*p.sw/p.sh/cw, r
	default:
		p.w, p.h = p.sw/cw, p.sh/ch
	}
	if p.image == 0 {
		t.dropPlaces(func(q *place) bool {
			same := q != p && !q.incomplete && q.image == 0 && q.alt == p.alt && q.row == p.row && q.col == p.col &&
				q.z == p.z && q.w == p.w && q.h == p.h
			if same {
				pic.follow(q.pic)
			}
			return same
		})
	}
}

func (t *Term) setBox(cmd *vt.KittyCommand, pic *Picture) {
	b := cellBox{cols: cmd.Columns, rows: cmd.Rows}
	if b.cols <= 0 {
		b.cols = (pic.w + t.img.cellW - 1) / t.img.cellW
	}
	if b.rows <= 0 {
		b.rows = (pic.h + t.img.cellH - 1) / t.img.cellH
	}
	if len(t.img.boxes) >= mostImages {
		clear(t.img.boxes)
	}
	t.img.boxes[[2]uint32{cmd.ImageID, cmd.PlacementID}] = b
}

func placeholderColor(id uint32) color.Color {
	id &= 0xffffff
	if id < 256 {
		return ansi.IndexedColor(id)
	}
	return color.RGBA{R: uint8(id >> 16), G: uint8(id >> 8), B: uint8(id), A: 0xff}
}

func (t *Term) writePlaceholders(cmd *vt.KittyCommand, box cellBox) bool {
	top := int64(0)
	if !t.emu.IsAltScreen() {
		top = t.historyLocked()
	}
	y := int(t.img.replay.row - top)
	if t.img.replay.row < 0 || y < 0 {
		return false
	}
	style := uv.Style{Fg: placeholderColor(cmd.ImageID)}
	if cmd.PlacementID != 0 {
		style.UnderlineColor = placeholderColor(cmd.PlacementID)
	}
	for r := range min(box.rows, t.emu.Height()-y) {
		for c := range min(box.cols, t.emu.Width()-t.img.replay.col) {
			text := string(kitty.Placeholder) + string(kitty.Diacritic(r)) + string(kitty.Diacritic(c))
			if high := cmd.ImageID >> 24; high != 0 {
				text += string(kitty.Diacritic(int(high)))
			}
			cell := uv.Cell{Content: text, Width: 1, Style: style}
			if old := t.emu.CellAt(t.img.replay.col+c, y+r); old != nil {
				cell.Style.Bg = old.Style.Bg
			}
			t.emu.SetCell(t.img.replay.col+c, y+r, &cell)
		}
	}
	return true
}

func (t *Term) deleteKitty(cmd *vt.KittyCommand) {
	kind, free := cmd.Delete, false
	if kind == 0 {
		kind = vt.KittyDeleteAll
	}
	if kind >= 'A' && kind <= 'Z' {
		kind, free = kind+'a'-'A', true
	}
	alt := t.emu.IsAltScreen()
	top := int64(0)
	if !alt {
		top = t.historyLocked()
	}
	cur := t.emu.CursorPosition()
	covers := func(p *place, x, y int) bool {
		row, col := float64(p.row-top)+p.dy, float64(p.col)+p.dx
		inX := x < 0 || float64(x)+1 > col && float64(x) < col+p.w
		inY := y < 0 || float64(y)+1 > row && float64(y) < row+p.h
		return inX && inY
	}
	var match func(p *place) bool
	switch kind {
	case vt.KittyDeleteAll:
		match = func(p *place) bool { return float64(p.row-top)+p.dy+p.h > 0 }
	case vt.KittyDeleteByID:
		match = func(p *place) bool {
			return p.image == cmd.ImageID && (cmd.PlacementID == 0 || p.id == cmd.PlacementID)
		}
	case vt.KittyDeleteIDRange:
		match = func(p *place) bool {
			return p.image != 0 && int(p.image) >= cmd.SourceX && int(p.image) <= cmd.SourceY
		}
	case vt.KittyDeleteAtCursor:
		match = func(p *place) bool { return covers(p, cur.X, cur.Y) }
	case vt.KittyDeleteAtCell:
		match = func(p *place) bool { return covers(p, cmd.SourceX-1, cmd.SourceY-1) }
	case vt.KittyDeleteAtCellZ:
		match = func(p *place) bool { return p.z == cmd.ZIndex && covers(p, cmd.SourceX-1, cmd.SourceY-1) }
	case vt.KittyDeleteAtColumn:
		match = func(p *place) bool { return covers(p, cmd.SourceX-1, -1) }
	case vt.KittyDeleteAtRow:
		match = func(p *place) bool { return covers(p, -1, cmd.SourceY-1) }
	case vt.KittyDeleteAtZIndex:
		match = func(p *place) bool { return p.z == cmd.ZIndex }
	default:
		return
	}
	gone := map[uint32]bool{}
	if kind == vt.KittyDeleteByID && cmd.PlacementID == 0 {
		gone[cmd.ImageID] = true
	}
	t.dropPlaces(func(p *place) bool {
		if p.alt != alt || !match(p) {
			return false
		}
		gone[p.image] = true
		return true
	})
	if kind == vt.KittyDeleteByID {
		for key := range t.img.boxes {
			if key[0] == cmd.ImageID && (cmd.PlacementID == 0 || key[1] == cmd.PlacementID) {
				delete(t.img.boxes, key)
			}
		}
	}
	if !free {
		return
	}
	for _, p := range t.img.places {
		delete(gone, p.image)
	}
	for id := range gone {
		delete(t.img.kitty, id)
		t.img.order = slices.DeleteFunc(t.img.order, func(o uint32) bool { return o == id })
	}
}

var diacriticIndex = func() map[rune]int {
	m := map[rune]int{}
	first := kitty.Diacritic(0)
	for i := 0; ; i++ {
		r := kitty.Diacritic(i)
		if i > 0 && r == first {
			return m
		}
		m[r] = i
	}
}()

func imageCell(content string) bool {
	return len(content) >= 4 && content[0] == 0xF4 && (vt.IsSixelMarker(content) || vt.IsKittyPlaceholder(content))
}

func pieceOf(c *uv.Cell) (imagePiece, bool) {
	if id, row, col, ok := vt.ParseSixelMarker(c.Content); ok {
		return imagePiece{ref: imageRef{sixel: true, id: id}, row: row, col: col, w: 1, h: 1}, id != 0
	}
	id, ok := vt.KittyPlaceholderImageID(c.Content, c.Style.Fg)
	if !ok {
		return imagePiece{}, false
	}
	p := imagePiece{ref: imageRef{id: id}, w: 1, h: 1}
	if u := c.Style.UnderlineColor; u != nil {
		p.ref.place, _ = vt.KittyPlaceholderImageID(string(kitty.Placeholder), u)
	}
	_, n := utf8.DecodeRuneInString(c.Content)
	marks := 0
	for _, r := range c.Content[n:] {
		v, ok := diacriticIndex[r]
		if !ok {
			break
		}
		switch marks {
		case 0:
			p.row = v
		case 1:
			p.col = v
		}
		marks++
	}
	return p, marks >= 2
}

func (t *Term) notePiece(c *uv.Cell, x, y int) {
	p, ok := pieceOf(c)
	if !ok {
		return
	}
	p.x, p.y = x, y
	if n := len(t.img.pieces); n > 0 {
		if q := &t.img.pieces[n-1]; q.y == y && q.x+q.w == x && q.ref == p.ref && q.row == p.row && q.col+q.w == p.col {
			q.w++
			return
		}
	}
	t.img.pieces = append(t.img.pieces, p)
}

func joinPieces(pieces []imagePiece) []imagePiece {
	var out []imagePiece
	for _, p := range pieces {
		i := slices.IndexFunc(out, func(q imagePiece) bool {
			return q.ref == p.ref && q.x == p.x && q.w == p.w && q.col == p.col && q.y+q.h == p.y && q.row+q.h == p.row
		})
		if i < 0 {
			out = append(out, p)
			continue
		}
		out[i].h++
	}
	return out
}

func (t *Term) boxOf(ref imageRef) (cellBox, bool) {
	if b, ok := t.img.boxes[[2]uint32{ref.id, ref.place}]; ok {
		return b, true
	}
	if ref.place != 0 {
		return cellBox{}, false
	}
	best, found := uint32(math.MaxUint32), false
	for key := range t.img.boxes {
		if key[0] == ref.id && key[1] <= best {
			best, found = key[1], true
		}
	}
	return t.img.boxes[[2]uint32{ref.id, best}], found
}

func (t *Term) pieceImage(p imagePiece) (Image, bool) {
	cw, ch := float64(t.img.cellW), float64(t.img.cellH)
	var pic *Picture
	var x, y, w, h float64
	if p.ref.sixel {
		if pic = t.img.sixels[p.ref.id]; pic == nil {
			return Image{}, false
		}
		w, h = float64(pic.w)/cw, float64(pic.h)/ch
	} else {
		box, ok := t.boxOf(p.ref)
		if pic = t.img.kitty[p.ref.id]; pic == nil || !ok {
			return Image{}, false
		}
		scale := min(float64(box.cols)*cw/float64(pic.w), float64(box.rows)*ch/float64(pic.h))
		w, h = float64(pic.w)*scale/cw, float64(pic.h)*scale/ch
		x, y = (float64(box.cols)-w)/2, (float64(box.rows)-h)/2
	}
	x0, x1 := max(x, float64(p.col)), min(x+w, float64(p.col+p.w))
	y0, y1 := max(y, float64(p.row)), min(y+h, float64(p.row+p.h))
	if x1 <= x0 || y1 <= y0 {
		return Image{}, false
	}
	kx, ky := float64(pic.w)/w, float64(pic.h)/h
	return Image{
		Picture: pic,
		SrcX:    (x0 - x) * kx, SrcY: (y0 - y) * ky, SrcW: (x1 - x0) * kx, SrcH: (y1 - y0) * ky,
		X: float64(p.x-p.col) + x0, Y: float64(p.y-p.row) + y0, W: x1 - x0, H: y1 - y0,
	}, true
}

func (t *Term) framePictures(rows int) []Image {
	var out []Image
	alt := t.emu.IsAltScreen()
	top := t.topLocked()
	if alt {
		top = 0
	}
	oldest := t.emu.HistoryDropped()
	t.dropPlaces(func(p *place) bool {
		return !p.incomplete && (p.alt && !alt || !p.alt && float64(p.row)+p.dy+p.h <= float64(oldest))
	})
	places := slices.Clone(t.img.places)
	slices.SortStableFunc(places, func(a, b *place) int { return int(max(-1, min(1, int64(a.z)-int64(b.z)))) })
	for _, p := range places {
		y := float64(p.row-top) + p.dy
		if p.pic == nil || p.alt != alt || y+p.h <= 0 || y >= float64(rows+1) {
			continue
		}
		out = append(out, Image{
			Picture: p.pic, SrcX: p.sx, SrcY: p.sy, SrcW: p.sw, SrcH: p.sh,
			X: float64(p.col) + p.dx, Y: y, W: p.w, H: p.h, Behind: p.z < 0,
		})
	}
	for _, p := range joinPieces(t.img.pieces) {
		if im, ok := t.pieceImage(p); ok {
			out = append(out, im)
		}
	}
	for i := range out {
		out[i].Picture = out[i].Picture.shown()
	}
	return slices.DeleteFunc(out, func(im Image) bool { return im.Picture.Image() == nil && im.Picture.refused == "" })
}

func hexColor(c color.Color) string {
	if c == nil {
		return ""
	}
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	const digits = "0123456789abcdef"
	b := []byte{'#'}
	for _, v := range [3]uint8{n.R, n.G, n.B} {
		b = append(b, digits[v>>4], digits[v&15])
	}
	return string(b)
}

// Report is what the view tells the daemon it can show: its colours, and
// Kitty and sixel pictures.
func (t *Term) Report() daemonclient.ViewerReport {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := daemonclient.ViewerReport{Bg: hexColor(t.pal.Bg), Fg: hexColor(t.pal.Fg), Kitty: true, Sixel: true}
	list := make([]string, 0, len(t.pal.ANSI))
	for _, c := range t.pal.ANSI {
		if c == nil {
			return r
		}
		list = append(list, hexColor(c))
	}
	r.Palette = strings.Join(list, ",")
	return r
}
