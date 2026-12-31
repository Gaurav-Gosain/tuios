package session

import (
	"bytes"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

const (
	paneFrameGraphics = 'G'
	paneImagePart     = 128 << 10
)

func (p *PTY) streamState(maxScrollback int, images bool) (*TerminalState, int64, bool, paneGraphics) {
	if !images {
		st, first, ids := p.GetTerminalStateIDs(maxScrollback)
		return st, first, ids, paneGraphics{}
	}
	p.terminalMu.RLock()
	if p.terminal == nil {
		p.terminalMu.RUnlock()
		return nil, 0, false, paneGraphics{}
	}
	st, finish := snapshot.CapturePacked(p.terminal, p.terminal.Width(), p.terminal.Height(), maxScrollback, 0)
	st.Seq = p.vtSeq
	gfx := p.graphicsLocked(nil, true)
	gfx.numbers = p.terminal.KittyGuestImagesState()
	hc, ok := p.terminal.(historyCounter)
	var first int64
	if ok {
		first = hc.HistoryDropped() + int64(snapshotScrollbackFirst(st.ScrollbackLen, maxScrollback))
	}
	p.terminalMu.RUnlock()
	finish()
	if gfx.remap {
		_ = RemapSixelMarkers(st, gfx.keep)
	}
	return st, first, ok, gfx
}

func (p *PTY) imageCell() [2]int {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	if c, ok := p.terminal.(interface{ CellSize() (int, int) }); ok {
		w, h := c.CellSize()
		return [2]int{w, h}
	}
	return [2]int{vt.FallbackCellWidth, vt.FallbackCellHeight}
}

func (ps *paneStream) writeCell() error {
	if !ps.images {
		return nil
	}
	cell := ps.currentPTY().imageCell()
	if cell == ps.imageCell {
		return nil
	}
	ps.imageCell = cell
	return ps.writeGraphicsPart(daemonclient.PaneGraphics{CellWidth: cell[0], CellHeight: cell[1]})
}

func (ps *paneStream) writeGraphics() error {
	if !ps.images {
		return nil
	}
	ps.imageCell = ps.currentPTY().imageCell()
	head := daemonclient.PaneGraphics{CellWidth: ps.imageCell[0], CellHeight: ps.imageCell[1]}
	if ps.gfx.numbers != nil {
		b, err := jsonx.Marshal(ps.gfx.numbers)
		if err != nil {
			return err
		}
		head.Numbers = b
	}
	if err := ps.writeGraphicsPart(head); err != nil {
		return err
	}
	for _, s := range ps.gfx.sixels {
		for data := s.Data; len(data) > 0; {
			n := min(len(data), paneImagePart)
			if err := ps.writeGraphicsPart(daemonclient.PaneGraphics{Sixel: data[:n], ID: s.ID, More: n < len(data)}); err != nil {
				return err
			}
			data = data[n:]
		}
	}
	reader := ps.sub
	if reader == nil {
		reader = &ptySubscriber{}
		reader.readsPictures(ps.d, ps.cs)
	}
	pics := ps.namedPictures(reader)
	for i, k := range ps.gfx.kitty {
		if err := ps.writeKitty(k, pics[i], reader); err != nil {
			return err
		}
	}
	return nil
}

func (ps *paneStream) writeKitty(k KittyReplay, pic *viewerPicture, reader *ptySubscriber) error {
	data := k.Body
	if pic != nil {
		out, why := pic.give(reader)
		defer pic.gave()
		if why != "" {
			mark := pic.mark(why)
			mark.Row, mark.Col = k.Row, k.Col
			return ps.writeGraphicsPart(mark)
		}
		data = out[len("\x1b_") : len(out)-len("\x1b\\")]
	}
	for len(data) > 0 {
		n := min(len(data), paneImagePart)
		if err := ps.writeGraphicsPart(daemonclient.PaneGraphics{Kitty: data[:n], Row: k.Row, Col: k.Col, More: n < len(data)}); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func (ps *paneStream) namedPictures(reader *ptySubscriber) map[int]*viewerPicture {
	pics := make(map[int]*viewerPicture)
	var batch []*viewerPicture
	for i, k := range ps.gfx.kitty {
		keys, _, _ := bytes.Cut(k.Body, []byte{';'})
		if !fileTransmitKeys(keys) {
			continue
		}
		cmd, err := vt.ParseKittyCommand(k.Body[1:])
		if err != nil || cmd == nil {
			continue
		}
		pic := newViewerPicture(cmd, k.Body, nil)
		pic.spent = true
		pic.ask(reader)
		pics[i] = pic
		batch = append(batch, pic)
	}
	if len(batch) > 0 {
		ps.currentPTY().queuePictures(batch)
	}
	return pics
}

func (ps *paneStream) writePicture(c ptyChunk, pic *viewerPicture, end int64) error {
	switch {
	case c.frame == nil:
		ps.sub.queued.Add(-int64(len(c.data)))
	case !c.frame.take():
		return nil
	}
	data, why := pic.give(ps.sub)
	defer pic.gave()
	ps.currentPTY().wakePacer()
	if end-c.size() < ps.pos {
		ps.pos = max(ps.pos, end)
		return nil
	}
	ps.pos = end
	if why == "" {
		return ps.writeSeqFrame(paneFrameOutput, end, data)
	}
	mark := pic.mark(why)
	mark.AtCursor = true
	return ps.writeGraphicsPart(mark)
}

func (g paneGraphics) size() (n int64) {
	for _, s := range g.sixels {
		n += int64(len(s.Data))
	}
	for _, k := range g.kitty {
		n += int64(len(k.Body))
	}
	return n
}

func (p *PTY) namedPicturesSince(seq int64) bool {
	p.outputMu.RLock()
	defer p.outputMu.RUnlock()
	if p.output == nil {
		return false
	}
	from := max(0, p.output.Len()-int(max(0, p.outputSeq-seq)))
	missed := p.output.AppendTo(nil, from, p.output.Len())
	for {
		_, rest, ok := bytes.Cut(missed, []byte("\x1b_G"))
		if !ok {
			return false
		}
		keys, _, _ := bytes.Cut(rest[:min(len(rest), maxGfxHeader)], []byte{';'})
		if fileTransmitKeys(keys) {
			return true
		}
		missed = rest
	}
}

func (ps *paneStream) writeGraphicsPart(g daemonclient.PaneGraphics) error {
	b, err := jsonx.Marshal(g)
	if err != nil {
		return err
	}
	return ps.writeFrame(paneFrameGraphics, b)
}
