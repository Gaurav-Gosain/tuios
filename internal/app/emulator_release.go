package app

import (
	"sync"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/memtrim"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

var emulatorReleaseEvery = sync.OnceValue(session.CleanupEvery)

func (m *OS) releaseEmulatorScratch(now time.Time) {
	if !m.emulatorReleasePending || now.Sub(m.emulatorReleasedAt) < emulatorReleaseEvery() {
		return
	}
	m.emulatorReleasedAt = now
	pending := false
	for _, w := range m.Windows {
		if w != nil && !w.TryReleaseEmulatorScratch() {
			pending = true
		}
	}
	m.emulatorReleasePending = pending
	m.frameBuffersReleaseDue = true
	memtrim.Request()
}

func (m *OS) releaseFrameBuffers() {
	if m.screen != nil && !m.screen.ForgetFrame() {
		return
	}
	m.frameBuffersReleaseDue = false
	m.renderCanvas = nil
	m.canvasIsFrame = false
	m.kept = keptCanvas{}
	m.directHold.drawn = false
	m.directHold.saved = nil
	for _, pd := range m.direct.draws {
		pd.snap, pd.snapRows, pd.snapCols = nil, 0, 0
	}
}

func (m *OS) shownFrame() *uv.Buffer {
	if m.screen == nil {
		return nil
	}
	return m.screen.Shown()
}

func (m *OS) emulatorReleaseDue() (time.Time, bool) {
	if !m.emulatorReleasePending {
		return time.Time{}, false
	}
	return m.emulatorReleasedAt.Add(emulatorReleaseEvery()), true
}
