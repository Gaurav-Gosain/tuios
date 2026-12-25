package terminal

import (
	"context"
	"errors"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt/snapshot"
)

const historyReadLines = 1024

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
	for next := h.first; next < h.last; {
		start, before := next, min(next+historyReadLines, h.last)
		page, err := h.page(ctx, before, int(before-next))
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
		if next == start {
			return errHistoryShort
		}
	}
	return nil
}

func (h *HistoryRead) page(ctx context.Context, before int64, limit int) (*snapshot.HistoryPage, error) {
	type reply struct {
		page *snapshot.HistoryPage
		err  error
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	got := make(chan reply, 1)
	go func() {
		page, err := h.fetch(before, limit)
		got <- reply{page, err}
	}()
	select {
	case r := <-got:
		return r.page, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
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
