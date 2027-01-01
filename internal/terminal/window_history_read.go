package terminal

import (
	"context"
	"errors"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt/snapshot"
)

const (
	historyReadLines = 1024
	historyReadAhead = 32
	historyReadQuick = time.Second
)

// ErrHistoryGone says that the daemon dropped or renumbered lines before a
// HistoryRead got them.
var ErrHistoryGone = errors.New("the daemon no longer holds the lines")

var errHistoryShort = errors.New("the daemon sent fewer lines than it holds")

// HistoryRead is a range of history lines that only the daemon holds. It names
// the lines by the daemon's numbers and epoch, so it stays on its text while
// the pane prints more. It does not use the pages the window keeps to draw.
type HistoryRead struct {
	w           *Window
	fetch       HistoryFetch
	epoch       uint64
	base        int64
	first, last int64
}

// ReadHistory returns a read of the history lines from to end-1 that only the
// daemon holds, or nil when the window has every one of them. The caller holds
// the I/O lock.
func (w *Window) ReadHistory(from, end int) *HistoryRead {
	span := w.remoteLines()
	from, end = max(from, 0), min(end, span.n)
	if from >= end {
		return nil
	}
	r := w.remote.Load()
	first := span.first + int64(from)
	if r.held(first, end-from) == end-from {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return &HistoryRead{w: w, fetch: r.fetch, epoch: r.epoch, base: span.first, first: first, last: span.first + int64(end)}
}

// Len is how many lines the read covers.
func (h *HistoryRead) Len() int { return int(h.last - h.first) }

// End is one past the index of the last line, as the window counted its
// history lines when the read was made.
func (h *HistoryRead) End() int { return int(h.last - h.base) }

// Rows asks the daemon for the lines and calls fn with each one, oldest first,
// under the index it had when the read was made. It waits for the daemon, so
// it does not run on the update loop. It returns ErrHistoryGone when a line is
// gone, and the error of ctx when that ends first. fn then saw only a part.
func (h *HistoryRead) Rows(ctx context.Context, fn func(index int, line uv.Line, wrapped, padded bool)) error {
	var waiting []historyAsk
	asked, ahead := h.first, 1
	for next := h.first; next < h.last; {
		for len(waiting) < ahead && asked < h.last {
			before := min(asked+historyReadLines, h.last)
			waiting = append(waiting, h.ask(asked, before))
			asked = before
		}
		ask := waiting[0]
		waiting = waiting[1:]
		start, before := next, ask.before
		page, took, err := ask.wait(ctx)
		switch {
		case err != nil:
			return err
		case page == nil || page.Epoch != h.epoch || page.Base > next:
			return ErrHistoryGone
		}
		err = h.lines(page, func(number int64, line uv.Line, wrapped, padded bool) {
			if number == next && next < before {
				fn(int(number-h.base), line, wrapped, padded)
				next++
			}
		})
		if err != nil {
			return err
		}
		switch {
		case next == start:
			return errHistoryShort
		case next < before:
			waiting = append([]historyAsk{h.ask(next, before)}, waiting...)
		case took < historyReadQuick:
			ahead = min(2*ahead, historyReadAhead)
		default:
			ahead = 1
		}
	}
	return nil
}

type historyAnswer struct {
	page *snapshot.HistoryPage
	took time.Duration
	err  error
}

type historyAsk struct {
	before int64
	got    chan historyAnswer
}

func (h *HistoryRead) ask(from, before int64) historyAsk {
	got := make(chan historyAnswer, 1)
	go func() {
		began := time.Now()
		page, err := h.fetch(before, int(before-from))
		got <- historyAnswer{page, time.Since(began), err}
	}()
	return historyAsk{before, got}
}

func (a historyAsk) wait(ctx context.Context) (*snapshot.HistoryPage, time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	select {
	case r := <-a.got:
		return r.page, r.took, r.err
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
}

func (h *HistoryRead) lines(page *snapshot.HistoryPage, fn func(number int64, line uv.Line, wrapped, padded bool)) error {
	h.w.RLockIO()
	defer h.w.RUnlockIO()
	if h.w.Terminal == nil {
		return ErrHistoryGone
	}
	return page.Lines(h.w.Terminal, fn)
}
