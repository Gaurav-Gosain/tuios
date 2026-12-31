package app

import (
	"sync"
	"time"

	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/memtrim"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

var (
	emulatorReleaseEveryOnce sync.Once
	emulatorReleaseEveryVal  time.Duration
)

func emulatorReleaseEvery() time.Duration {
	emulatorReleaseEveryOnce.Do(func() { emulatorReleaseEveryVal = session.CleanupEvery() })
	return emulatorReleaseEveryVal
}

func (m *OS) releaseEmulatorScratch(now time.Time) {
	if now.Sub(m.emulatorReleasedAt) < emulatorReleaseEvery() {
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
	for _, w := range m.Windows {
		if w != nil {
			m.holdPaneContent(w)
		}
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

func (m *OS) shownFrame() *kcell.Buffer {
	if m.screen == nil {
		return nil
	}
	return m.screen.Shown()
}

func (m *OS) emulatorReleaseDue() (time.Time, bool) {
	newCanvas := m.renderCanvas == nil && !m.renderSkipped && !m.emulatorReleasedAt.IsZero()
	if !m.emulatorReleasePending && !m.frameBuffersReleaseDue && !newCanvas {
		return time.Time{}, false
	}
	return m.emulatorReleasedAt.Add(emulatorReleaseEvery()), true
}
