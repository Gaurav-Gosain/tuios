package app

import (
	"testing"
	"time"
)

// TestFrameBuffersAreReleasedAfterANoticeEnds: the release tick can be the
// tick that takes the last notice off the screen. That tick draws a frame, so
// it frees nothing, and an idle client gets no other tick by itself. The
// client must ask for one more.
func TestFrameBuffersAreReleasedAfterANoticeEnds(t *testing.T) {
	m, _ := holdingOS(t)
	keyFrame(m)
	if m.renderCanvas == nil {
		t.Fatal("the first frame made no canvas")
	}
	start := time.Now()
	m.frameRate.idle = true
	m.emulatorReleasePending = true
	m.emulatorReleasedAt = start.Add(-2 * emulatorReleaseEvery())
	m.Notifications = []Notification{{ID: "n", Message: "done", Type: "info", StartTime: start.Add(-time.Minute), Duration: time.Second}}
	m.Update(TickerMsg(start))
	keyFrame(m)
	if len(m.Notifications) != 0 || m.renderCanvas == nil {
		t.Fatalf("the tick was not the last frame of the notice: %d notices, canvas %v", len(m.Notifications), m.renderCanvas != nil)
	}
	for range 3 {
		m.frameRate.idle = true
		at, ok := m.emulatorReleaseDue()
		if !ok {
			break
		}
		m.Update(TickerMsg(at))
		keyFrame(m)
	}
	if m.renderCanvas != nil {
		t.Fatal("the idle client keeps its canvas and no tick is due to free it")
	}
	if at, ok := m.emulatorReleaseDue(); ok {
		t.Fatalf("the client has nothing left to free and still wakes at %v", at)
	}
}

// TestANewCanvasAfterTheReleaseIsFreedToo: the next wake is chosen before the
// frame is drawn. A notice that ends after the release makes a new canvas in
// that frame, and nothing else wakes an idle client. The wake must already
// count that canvas.
func TestANewCanvasAfterTheReleaseIsFreedToo(t *testing.T) {
	m, _ := holdingOS(t)
	keyFrame(m)
	now := time.Now()
	m.frameRate.idle = true
	m.emulatorReleasePending = true
	m.emulatorReleasedAt = now.Add(-2 * emulatorReleaseEvery())
	m.Update(TickerMsg(now))
	keyFrame(m)
	if m.renderCanvas != nil {
		t.Fatal("the release tick freed nothing")
	}
	m.Notifications = []Notification{{ID: "n", Message: "done", Type: "info", StartTime: now.Add(-time.Minute), Duration: time.Second}}
	m.Update(TickerMsg(now))
	at, ok := m.nextWake(now)
	keyFrame(m)
	if m.renderCanvas == nil {
		t.Fatal("the last frame of the notice made no canvas")
	}
	if !ok || at.After(now.Add(emulatorReleaseEvery())) {
		t.Fatalf("no tick is due to free the new canvas: %v at %v", ok, at.Sub(now))
	}
	m.frameRate.idle = true
	m.Update(TickerMsg(at))
	keyFrame(m)
	if m.renderCanvas != nil {
		t.Fatal("the tick did not free the new canvas")
	}
}
