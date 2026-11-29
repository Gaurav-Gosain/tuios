package app

import (
	"image"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

// Kitty images in a pane restored from the daemon.
//
// A snapshot holds cells and no images, so a pane rebuilt from one, on attach
// or on a switch back to its session, came back with its text and without its
// pictures (#2616). The daemon keeps each pane's graphics commands and the cell
// each was given at (session/kitty_replay.go). The client runs them through
// the pane's emulator right after the snapshot is laid down, with the cursor
// the passthrough reads set to that cell, so each image is uploaded and placed
// as when the program sent it. The program is not told: no answer goes back to
// it, and its cursor is not moved for the image.

// drawsImages reports whether this client shows kitty or sixel images, or
// draws them as glyphs, and so asks the daemon for a pane's images when it
// restores the pane.
func (m *OS) drawsImages() bool {
	if m.KittyPassthrough != nil && m.KittyPassthrough.IsEnabled() {
		return true
	}
	sp := m.SixelPassthrough
	return sp != nil && (sp.IsEnabled() || sp.DrawsSymbols())
}

// replaySixels registers the sixel images the daemon kept for w's pane, and
// gives the marker cells of state, the snapshot about to be applied, the ids
// they have here. The daemon's ids are its own: a marker whose image is not
// registered here gets id 0 and is drawn blank, and none can name another
// picture of this client. A sixel image's place is its marker cells, which
// the snapshot holds, so unlike a kitty image it needs no position, and it
// comes back in the scrollback as well as on the screen.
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
			if id := sp.Register(w.ID, cmd, image.Rect(0, 0, cols, rows)); id != 0 {
				ids[s.ID] = id
			}
		}
	}
	if err := session.RemapSixelMarkers(state, ids); err != nil {
		m.LogWarn("Failed to name the sixel images of window %s: %v", shortID(w.ID), err)
	}
}

// replayKittyGraphics runs cmds, the kept commands of w's pane, through w's
// passthrough. The caller has just restored w from the snapshot cmds came with.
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
			// Its row is older than the history this client holds.
			continue
		}
		kp.setReplay(w.ID, c.Col, c.Row)
		buf = append(append(append(buf[:0], "\x1b_"...), c.Body...), "\x1b\\"...)
		_, _ = w.Terminal.Write(buf)
	}
	kp.setReplay("", 0, 0)
}

// setReplay says the commands of windowID being written now are kept ones, at
// cell x, y. An empty windowID ends the replay.
func (kp *KittyPassthrough) setReplay(windowID string, x, y int) {
	kp.mu.Lock()
	kp.replayWin, kp.replayX, kp.replayY = windowID, x, y
	kp.mu.Unlock()
}

// replayCell is the cell a kept command of windowID is being run again at,
// and false when windowID is not being replayed.
func (kp *KittyPassthrough) replayCell(windowID string) (x, y int, ok bool) {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	if kp.replayWin == "" || kp.replayWin != windowID {
		return 0, 0, false
	}
	return kp.replayX, kp.replayY, true
}
