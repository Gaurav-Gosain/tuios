package app

import (
	"image"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func (m *OS) drawsImages() bool {
	if m.KittyPassthrough != nil && m.KittyPassthrough.IsEnabled() {
		return true
	}
	sp := m.SixelPassthrough
	return sp != nil && (sp.IsEnabled() || sp.DrawsSymbols())
}

func (m *OS) replaySixels(w *terminal.Window, state *session.TerminalState, sixels []session.SixelReplay) {
	if state == nil || len(sixels) == 0 || w == nil {
		return
	}
	ids := make(map[uint32]uint32, len(sixels))
	sp := m.SixelPassthrough
	cw, ch := w.CellPixelWidth, w.CellPixelHeight
	if sp != nil && (sp.IsEnabled() || sp.DrawsSymbols()) && cw > 0 && ch > 0 {
		for _, s := range sixels {
			cmd := vt.ParseSixelCommand(s.Data)
			if cmd == nil {
				continue
			}
			cmd.CellWidth, cmd.CellHeight = cw, ch
			rows, cols := vt.SixelCells(cmd, cw, ch)
			if id := sp.Register(w.ID, cmd, image.Rect(0, 0, cols, rows), nil); id != 0 {
				ids[s.ID] = id
			}
		}
	}
	if err := session.RemapSixelMarkers(state, ids); err != nil {
		m.LogWarn("Failed to name the sixel images of window %s: %v", shortID(w.ID), err)
	}
}

func (m *OS) replayKittyGraphics(w *terminal.Window, cmds []session.KittyReplay) {
	kp := m.KittyPassthrough
	if len(cmds) == 0 || kp == nil || !kp.IsEnabled() || w == nil {
		return
	}
	w.LockIO()
	defer w.UnlockIO()
	if w.Terminal == nil {
		return
	}
	history := w.Terminal.ScrollbackLen() //tuios:allow-history the kitty placements count rows in the client emulator
	var buf []byte
	for _, c := range cmds {
		if history+c.Row < 0 {
			continue
		}
		kp.setReplay(w.ID, c.Col, c.Row)
		buf = append(append(append(buf[:0], "\x1b_"...), c.Body...), "\x1b\\"...)
		_, _ = w.Terminal.Write(buf)
	}
	kp.setReplay("", 0, 0)
}

func (kp *KittyPassthrough) setReplay(windowID string, x, y int) {
	kp.mu.Lock()
	kp.replayWin, kp.replayX, kp.replayY = windowID, x, y
	kp.mu.Unlock()
}

func (kp *KittyPassthrough) replayCell(windowID string) (x, y int, ok bool) {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	if kp.replayWin == "" || kp.replayWin != windowID {
		return 0, 0, false
	}
	return kp.replayX, kp.replayY, true
}
