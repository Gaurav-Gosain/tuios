package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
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
