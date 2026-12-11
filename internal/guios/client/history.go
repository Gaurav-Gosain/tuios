package client

import (
	"encoding/binary"
	"math"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const historyFetch = 1000

// HistoryHolder is the terminal that FetchHistory adds rows to.
type HistoryHolder interface {
	// PrependHistory adds rows, as the daemon encodes them, above the
	// oldest row the terminal holds.
	PrependHistory(rows []byte) (int, error)
	// HistoryRows is the number of history rows the terminal holds.
	HistoryRows() int
}

type history struct {
	mu         sync.Mutex
	next       int64
	nextOK     bool
	first      int64
	ok         bool
	gen        uint64
	unwritten  bool
	busy, done bool
}

func (h *history) idFrame(p []byte) {
	if len(p) < 8 {
		return
	}
	h.mu.Lock()
	h.next, h.nextOK = int64(binary.BigEndian.Uint64(p)), true
	h.mu.Unlock()
}

func (h *history) snapshot() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.first, h.ok = h.next, h.nextOK
	h.nextOK, h.done, h.unwritten = false, false, true
	h.gen++
	return h.ok
}

func (h *history) written() {
	h.mu.Lock()
	h.unwritten = false
	h.mu.Unlock()
}

// FetchHistory adds the pane's history rows above those t holds, when the
// daemon gives row ids and has older rows. The terminal calls for it as
// its view nears the top (terminal.Options.OnNearTop). It blocks on the
// daemon: call it on a goroutine of its own.
func (s *Stream) FetchHistory(t HistoryHolder) {
	h := &s.hist
	h.mu.Lock()
	if t == nil || !h.ok || h.done || h.busy || h.unwritten {
		h.mu.Unlock()
		return
	}
	h.busy = true
	before, gen := h.first, h.gen
	h.mu.Unlock()
	if held := s.heldOldest(t); held > before {
		before = held
	}
	raw, err := s.c.verb("pane-history", map[string]any{"session": s.session, "window": s.window, "before": before, "count": historyFetch})
	h.mu.Lock()
	defer h.mu.Unlock()
	h.busy = false
	var r struct {
		Rows  string `json:"rows"`
		First int64  `json:"first"`
		Count int    `json:"count"`
	}
	if err == nil {
		err = jsonx.Unmarshal(raw, &r)
	}
	switch {
	case err != nil:
		debugf("pane-history %s: %v", s.window, err)
		h.ok = false
		return
	case r.Count == 0:
		h.done = true
		return
	case h.gen != gen || h.unwritten || !h.ok:
		return
	}
	if _, err := t.PrependHistory([]byte(r.Rows)); err == nil {
		h.first = r.First
	}
}

func (s *Stream) heldOldest(t HistoryHolder) int64 {
	n := t.HistoryRows()
	if n == 0 {
		return 0
	}
	raw, err := s.c.verb("pane-history", map[string]any{"session": s.session, "window": s.window, "before": int64(math.MaxInt64), "count": 1})
	if err != nil {
		return 0
	}
	var r struct {
		First int64 `json:"first"`
	}
	if jsonx.Unmarshal(raw, &r) != nil {
		return 0
	}
	return r.First - int64(n) + 1
}
