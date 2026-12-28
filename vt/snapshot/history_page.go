package snapshot

import (
	"fmt"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

// HistoryPage is a run of history lines in the packed wire form, numbered as
// vt.Terminal.ScrollbackBase numbers them. A client that keeps less history
// than its source asks the source for the older lines a page at a time.
type HistoryPage struct {
	// First is the number of the first line the page holds.
	First int64 `json:"first"`
	// Base and End are the source's oldest history line number and one past
	// its newest, when the page was read. A line below Base is gone.
	Base int64 `json:"base"`
	End  int64 `json:"end"`
	// Epoch is the source's vt.Terminal.ScrollbackEpoch when the page was
	// read. Lines read in another epoch have other numbers.
	Epoch uint64 `json:"epoch,omitempty"`
	// Packed holds the lines, oldest first, as State.PackedScrollback holds
	// them, with their style table, soft-wrap flags and padding flags.
	Packed []byte       `json:"packed,omitempty"`
	Styles []StyleState `json:"styles,omitempty"`
	Wraps  []byte       `json:"wraps,omitempty"`
	Pads   []byte       `json:"pads,omitempty"`
}

// Len is how many lines the page holds.
func (p *HistoryPage) Len() int { return packedRowCount(p.Packed) }

// CaptureHistoryPage reads up to limit history lines of t that come before
// line number before, the newest of them last. It copies the lines while the
// caller holds t's lock, and returns finish, which packs them without reading
// t. The page holds no lines until finish has run. A terminal that does not
// number its history returns a nil page. Lines before the oldest the terminal
// holds are gone, and a page for them is empty. The caller bounds limit: the
// page is as long as the history allows.
func CaptureHistoryPage(t vt.Terminal, before int64, limit int) (page *HistoryPage, finish func()) {
	base, ok := t.ScrollbackBase()
	if !ok {
		return nil, func() {}
	}
	n := t.ScrollbackLen()
	before = min(max(before, base), base+int64(n))
	end := before - base
	from := max(end-int64(max(limit, 0)), 0)
	return CaptureHistoryRange(t, int(from), int(end))
}

// CaptureHistoryRange copies history rows [from, end) for packing after the
// terminal lock is released. An unnumbered terminal uses row indices.
func CaptureHistoryRange(t vt.Terminal, from, end int) (page *HistoryPage, finish func()) {
	base, _ := t.ScrollbackBase()
	page = &HistoryPage{First: base + int64(from), Base: base, End: base + int64(t.ScrollbackLen()), Epoch: t.ScrollbackEpoch()}
	history := t.CopyScrollback(from, end)
	return page, func() {
		p := newRowPacker()
		page.Packed, page.Wraps, page.Pads, _ = packHistory(p, colorWireCache{}, history, nil)
		page.Styles = p.styles
	}
}

// Lines calls fn with each line of the page, oldest first, and its number
// and flags. Colours resolve against t's palette. Each line is new, so fn
// may keep it.
func (p *HistoryPage) Lines(t vt.Terminal, fn func(number int64, line uv.Line, wrapped, padded bool)) error {
	styles := resolveStyles(t, p.Styles)
	n := p.Len()
	wraps, pads := wrapFlags(p.Wraps, n), wrapFlags(p.Pads, n)
	return walkPacked(p.Packed, len(styles), func(y int, row []packedCell) error {
		fn(p.First+int64(y), packedLine(row, styles, make(uv.Line, len(row))), wraps[y], pads[y])
		return nil
	})
}

// AppendTo primes a fresh terminal with the page's rows past skip, before
// Apply restores the screen and the most recent rows. A write flushes the
// pending restore on unnumbered backends before the next page replaces its
// wrap flags. It also bounds the number of decoded rows held at once.
func (p *HistoryPage) AppendTo(t vt.Terminal, skip int) error {
	n := p.Len()
	if skip < 0 || skip > n {
		return fmt.Errorf("history page has %d rows, cannot skip %d", n, skip)
	}
	styles := directStyles{styles: resolveStyles(t, p.Styles)}
	if err := styles.appendHistory(t, p.Packed, skip); err != nil {
		return err
	}
	t.RestoreSoftWraps(nil, wrapFlags(p.Wraps, n)[skip:])
	t.RestorePads(nil, wrapFlags(p.Pads, n)[skip:])
	if _, numbered := t.ScrollbackBase(); !numbered {
		if _, err := t.Write(nil); err != nil {
			return fmt.Errorf("flushing history: %w", err)
		}
	}
	return nil
}
