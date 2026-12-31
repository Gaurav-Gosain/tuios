package client

import (
	"context"
	"encoding/binary"
	"math"
	"slices"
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
	mu        sync.Mutex
	next      int64
	nextOK    bool
	first     int64
	ok        bool
	gen       uint64
	unwritten bool
	fetch     sync.Mutex
	done      bool

	searchRows   int
	searchBytes  int
	searchMemory int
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
	if !s.hist.fetch.TryLock() {
		return
	}
	defer s.hist.fetch.Unlock()
	_, err := s.fetchHistory(context.Background(), t, 0)
	if err != nil {
		debugf("pane-history %s: %v", s.window, err)
	}
}

const (
	searchRows   = 50000
	searchBytes  = 16 << 20
	searchMemory = 160 << 20
)

// FetchSearchHistory adds older output in one terminal rebuild. It reports
// when the pane reached its row or byte budget before the oldest row.
func (s *Stream) FetchSearchHistory(ctx context.Context, t HistoryHolder, cols int) (bool, error) {
	s.hist.fetch.Lock()
	defer s.hist.fetch.Unlock()
	return s.fetchHistory(ctx, t, max(1, cols))
}

type historyPage struct {
	Rows   string `json:"rows"`
	First  int64  `json:"first"`
	Count  int    `json:"count"`
	Oldest int64  `json:"oldest"`
}

func (s *Stream) page(before int64, count int) (historyPage, error) {
	raw, err := s.c.verb("pane-history", map[string]any{"session": s.session, "window": s.window, "before": before, "count": count})
	var page historyPage
	if err == nil {
		err = jsonx.Unmarshal(raw, &page)
	}
	return page, err
}

func (s *Stream) fetchHistory(ctx context.Context, t HistoryHolder, cols int) (bool, error) {
	h := &s.hist
	h.mu.Lock()
	if t == nil || !h.ok || h.done || h.unwritten || ctx.Err() != nil {
		h.mu.Unlock()
		return false, nil
	}
	before, gen := h.first, h.gen
	h.mu.Unlock()
	if held := s.heldOldest(t); held > before {
		before = held
	}
	return h.prepend(ctx, t, cols, before, gen, s.page)
}

func (h *history) prepend(ctx context.Context, t HistoryHolder, cols int, before int64, gen uint64, read func(int64, int) (historyPage, error)) (bool, error) {
	var pages []string
	var rows, size, memory int
	var done, limited bool
	for !done {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		count := historyFetch
		if cols > 0 {
			count = min(2000, searchRows-h.searchRows-rows)
			if count <= 0 {
				limited = true
				break
			}
		}
		p, err := read(before, count)
		if err != nil {
			return false, err
		}
		if p.Count <= 0 || p.First >= before || p.Rows == "" {
			done = true
			break
		}
		cost := 16 * (cols + 1) * (p.Count + len(p.Rows)/max(cols, 1) + 1)
		if cols > 0 && (p.Count > count || size+len(p.Rows) > searchBytes-h.searchBytes || memory+cost > searchMemory-h.searchMemory) {
			limited = true
			break
		}
		pages = append(pages, p.Rows)
		rows += p.Count
		size += len(p.Rows)
		memory += cost
		before = p.First
		done = before <= p.Oldest
		if cols == 0 {
			break
		}
	}
	slices.Reverse(pages)
	data := make([]byte, 0, size)
	for _, page := range pages {
		data = append(data, page...)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.gen != gen || h.unwritten || !h.ok || ctx.Err() != nil {
		return false, ctx.Err()
	}
	if len(data) > 0 {
		added, err := t.PrependHistory(data)
		if err != nil {
			return false, err
		}
		if added <= 0 {
			return true, nil
		}
		h.first = before
		if cols > 0 {
			h.searchRows += rows
			h.searchBytes += size
			h.searchMemory += memory
		}
	}
	h.done = done
	return limited, nil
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
