package client

import (
	"context"
	"strings"
	"testing"
)

type heldHistory struct {
	data   string
	writes int
}

func (h *heldHistory) HistoryRows() int { return strings.Count(h.data, "\n") }
func (h *heldHistory) PrependHistory(b []byte) (int, error) {
	h.writes++
	h.data = string(b) + h.data
	return h.HistoryRows(), nil
}

func TestSearchHistoryPages(t *testing.T) {
	h := &history{ok: true, first: 51000}
	held := &heldHistory{}
	read := func(before int64, count int) (historyPage, error) {
		if count > 2000 {
			t.Fatal(count)
		}
		return historyPage{First: before - int64(count), Count: count, Rows: strings.Repeat(string(rune('a'+(before-3000)/2000))+"\n", count)}, nil
	}
	limited, err := h.prepend(t.Context(), held, 80, h.first, 0, read)
	if err != nil || !limited || h.first != 1000 || held.HistoryRows() != 50000 || held.writes != 1 || !strings.HasPrefix(held.data, "a\n") || !strings.HasSuffix(held.data, "y\n") {
		t.Fatal(h, held.writes, held.HistoryRows(), err)
	}
	_, _ = h.prepend(t.Context(), held, 80, h.first, 0, read)
	if held.writes != 1 {
		t.Fatal("reopening Find bypassed the cap")
	}
}

func TestSearchHistoryDropsStalePages(t *testing.T) {
	for _, stale := range []bool{true, false} {
		h := &history{ok: true, first: 1}
		held := &heldHistory{}
		ctx, cancel := context.WithCancel(t.Context())
		_, _ = h.prepend(ctx, held, 80, h.first, 0, func(int64, int) (historyPage, error) {
			if stale {
				h.snapshot()
			} else {
				cancel()
			}
			return historyPage{Count: 1, Rows: "old\n"}, nil
		})
		cancel()
		if held.writes != 0 {
			t.Fatal("stale history")
		}
	}
}

func TestSearchHistoryByteLimits(t *testing.T) {
	for _, h := range []*history{{ok: true, searchBytes: searchBytes - 1}, {ok: true, searchMemory: searchMemory - 1}} {
		held := &heldHistory{}
		limited, err := h.prepend(t.Context(), held, 80, 1, 0, func(int64, int) (historyPage, error) {
			return historyPage{Rows: "test\n", Count: 1}, nil
		})
		if err != nil || !limited || held.writes != 0 {
			t.Fatal(limited, err, held)
		}
	}
}
