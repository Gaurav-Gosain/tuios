package terminal

import (
	"sync"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

// HistoryFetch reads up to max history lines before line number before from
// the daemon. A nil page says the daemon does not number the pane's history.
type HistoryFetch func(before int64, max int) (*snapshot.HistoryPage, error)

const (
	historyPageLines = 256
	maxHistoryPages  = 64
	maxWantedPages   = 4
	historyRetry     = 2 * time.Second
)

type remoteHistory struct {
	mu    sync.Mutex
	fetch HistoryFetch

	known, lost bool
	daemonBase  int64
	epoch       uint64
	localEpoch  uint64
	notedBase   int64

	pages  map[int64]*historyPage
	used   []int64
	failed map[int64]time.Time
	gen    uint64

	wanted   []wantedPage
	reading  bool
	inFlight wantedPage
}

type wantedPage struct {
	idx   int64
	local uint64
}

type historyPage struct {
	first       int64
	lines       []uv.Line
	wraps, pads []bool
}

func pageIndex(n int64) int64 {
	if n < 0 {
		return (n - historyPageLines + 1) / historyPageLines
	}
	return n / historyPageLines
}

// SetHistorySource sets how the window reads lines only its daemon holds,
// or with nil, that it reads none.
func (w *Window) SetHistorySource(fetch HistoryFetch) {
	r := w.remoteState()
	r.mu.Lock()
	r.fetch = fetch
	r.mu.Unlock()
}

// NoteDaemonHistory records the daemon's oldest line number and epoch from a
// snapshot the window's emulator was built from. It is not numbered when the
// daemon does not number its history. The caller holds the I/O lock it
// applied the snapshot under.
func (w *Window) NoteDaemonHistory(base int64, epoch uint64, numbered bool) {
	if w.Terminal == nil {
		return
	}
	local := w.Terminal.ScrollbackEpoch()
	localBase, _ := w.Terminal.ScrollbackBase()
	r := w.remoteState()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gen++
	r.notedBase = localBase
	if !numbered {
		r.known, r.lost = false, false
		r.dropPages()
		return
	}
	if epoch != r.epoch {
		r.dropPages()
	}
	r.known, r.lost, r.daemonBase, r.epoch, r.localEpoch = true, false, base, epoch, local
}

func (w *Window) remoteState() *remoteHistory {
	if r := w.remote.Load(); r != nil {
		return r
	}
	w.remote.CompareAndSwap(nil, &remoteHistory{})
	return w.remote.Load()
}

type remoteSpan struct {
	n     int
	first int64
	local uint64
}

func (w *Window) remoteLines() remoteSpan {
	r := w.remote.Load()
	if r == nil || w.Terminal == nil {
		return remoteSpan{}
	}
	base, ok := w.Terminal.ScrollbackBase()
	if !ok {
		return remoteSpan{}
	}
	local := w.Terminal.ScrollbackLen()
	epoch := w.Terminal.ScrollbackEpoch()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fetch == nil {
		return remoteSpan{}
	}
	if r.known && epoch != r.localEpoch {
		r.known, r.lost = false, true
		r.dropPages()
		r.gen++
	}
	if !r.known {
		if r.lost {
			r.requestLocked(w, pageIndex(base-1), epoch)
		}
		return remoteSpan{}
	}
	if local == 0 && base != r.notedBase {
		r.daemonBase = max(r.daemonBase, base)
	}
	if base <= r.daemonBase {
		return remoteSpan{}
	}
	return remoteSpan{n: int(base - r.daemonBase), first: r.daemonBase, local: epoch}
}

func (r *remoteHistory) line(w *Window, n int64, local uint64, ask bool) (line uv.Line, wrapped, padded, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx := pageIndex(n)
	p := r.pages[idx]
	if p == nil {
		if ask {
			r.requestLocked(w, idx, local)
		}
		return nil, false, false, false
	}
	r.touchLocked(idx)
	i := int(n - p.first)
	if i < 0 || i >= len(p.lines) {
		return nil, false, false, false
	}
	return p.lines[i], p.wraps[i], p.pads[i], true
}

func (r *remoteHistory) held(first int64, n int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	held := 0
	for _, p := range r.pages {
		lo, hi := max(p.first, first), min(p.first+int64(len(p.lines)), first+int64(n))
		held += int(max(hi-lo, 0))
	}
	return held
}

func (r *remoteHistory) requestLocked(w *Window, idx int64, local uint64) {
	if r.fetch == nil || time.Since(r.failed[idx]) < historyRetry {
		return
	}
	if r.reading && r.inFlight == (wantedPage{idx: idx, local: local}) {
		return
	}
	for i, want := range r.wanted {
		if want.idx == idx {
			r.wanted = append(r.wanted[:i], r.wanted[i+1:]...)
			break
		}
	}
	r.wanted = append(r.wanted, wantedPage{idx: idx, local: local})
	if len(r.wanted) > maxWantedPages {
		r.wanted = r.wanted[len(r.wanted)-maxWantedPages:]
	}
	if !r.reading {
		r.reading = true
		go w.readHistoryPages(r)
	}
}

func (w *Window) readHistoryPages(r *remoteHistory) {
	for {
		r.mu.Lock()
		if len(r.wanted) == 0 || r.fetch == nil {
			r.wanted, r.reading = nil, false
			r.mu.Unlock()
			return
		}
		want := r.wanted[len(r.wanted)-1]
		r.wanted = r.wanted[:len(r.wanted)-1]
		r.inFlight = want
		fetch := r.fetch
		r.mu.Unlock()
		w.readHistoryPage(r, fetch, want)
	}
}

// LoadHistory reads the lines from to end-1 of the history that only the
// daemon holds, and waits for them. A line that is not read yet is blank, so a
// reader that keeps what it reads, such as a copy, calls this first. It
// returns how many of the lines are still not read. It also returns how far
// the indexes moved: the daemon can drop its oldest lines meanwhile, and each
// line then has a lower index. The caller does not hold the I/O lock.
func (w *Window) LoadHistory(from, end int) (unread, moved int) {
	r := w.remote.Load()
	if r == nil {
		return 0, 0
	}
	span := w.remoteLinesSync()
	from, end = max(from, 0), min(end, span.n)
	if from >= end {
		return 0, 0
	}
	first, last := span.first+int64(from), span.first+int64(end)
	r.mu.Lock()
	fetch := r.fetch
	r.mu.Unlock()
	newest := pageIndex(last - 1)
	oldest := max(pageIndex(first), newest-maxHistoryPages+1)
	for idx := newest; idx >= oldest; idx-- {
		lo, hi := max(idx*historyPageLines, first), min((idx+1)*historyPageLines, last)
		if r.keepHeld(idx, lo, int(hi-lo)) {
			continue
		}
		if fetch == nil || !w.readHistoryPage(r, fetch, wantedPage{idx: idx, local: span.local}) {
			break
		}
	}
	return int(last-first) - r.held(first, int(last-first)), int(span.first - w.remoteLinesSync().first)
}

func (w *Window) remoteLinesSync() remoteSpan {
	w.RLockIO()
	defer w.RUnlockIO()
	return w.remoteLines()
}

func (r *remoteHistory) keepHeld(idx, first int64, n int) bool {
	if r.held(first, n) < n {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.touchLocked(idx)
	return true
}

func (w *Window) readHistoryPage(r *remoteHistory, fetch HistoryFetch, want wantedPage) (stored bool) {
	page, err := fetch((want.idx+1)*historyPageLines, historyPageLines)
	var p *historyPage
	var local uint64
	held := false
	w.RLockIO()
	if w.Terminal != nil {
		held = true
		local = w.Terminal.ScrollbackEpoch()
		if err == nil && page != nil {
			p = &historyPage{first: page.First}
			_ = page.Lines(w.Terminal, func(_ int64, line uv.Line, wrapped, padded bool) {
				p.lines = append(p.lines, line)
				p.wraps = append(p.wraps, wrapped)
				p.pads = append(p.pads, padded)
			})
		}
	}
	w.RUnlockIO()
	w.LockIO()
	if held && (w.Terminal == nil || w.Terminal.ScrollbackEpoch() != local) {
		held = false
	}
	r.mu.Lock()
	stale := !held || (local != want.local && !(r.known && local == r.localEpoch))
	switch {
	case err != nil:
		if r.failed == nil {
			r.failed = map[int64]time.Time{}
		}
		r.failed[want.idx] = time.Now()
	case stale:
	case page == nil:
		r.known, r.lost = false, false
		r.dropPages()
	default:
		if page.Epoch != r.epoch {
			r.dropPages()
			r.epoch = page.Epoch
		}
		r.daemonBase, r.known, r.lost, r.localEpoch = page.Base, true, false, local
		if len(p.lines) > 0 {
			r.keepLocked(want.idx, p)
			stored = true
		}
	}
	r.gen++
	r.mu.Unlock()
	w.UnlockIO()

	w.wakeRenderer()
	if err != nil {
		time.AfterFunc(historyRetry+100*time.Millisecond, w.wakeRenderer)
	}
	return stored
}

func (w *Window) wakeRenderer() {
	w.HasNewOutput.Store(true)
	select {
	case w.PTYDataChan <- struct{}{}:
	default:
	}
}

func (r *remoteHistory) keepLocked(idx int64, p *historyPage) {
	if r.pages == nil {
		r.pages = map[int64]*historyPage{}
	}
	r.pages[idx] = p
	r.touchLocked(idx)
	for len(r.used) > maxHistoryPages {
		delete(r.pages, r.used[0])
		r.used = r.used[1:]
	}
}

func (r *remoteHistory) touchLocked(idx int64) {
	for i, u := range r.used {
		if u == idx {
			r.used = append(r.used[:i], r.used[i+1:]...)
			break
		}
	}
	r.used = append(r.used, idx)
}

func (r *remoteHistory) dropPages() {
	r.pages, r.used, r.failed, r.wanted = nil, nil, nil, nil
}

func (w *Window) remoteGeneration() uint64 {
	r := w.remote.Load()
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gen
}

// UnreadHistory is how many lines of the history only the daemon holds and
// no page has brought yet: lines a search of the whole history did not see.
func (w *Window) UnreadHistory() int {
	span := w.remoteLines()
	if span.n == 0 {
		return 0
	}
	return span.n - w.remote.Load().held(span.first, span.n)
}

func remoteText(line uv.Line, buf []vt.TextCell) []vt.TextCell {
	buf = buf[:0]
	for i := range line {
		c := &line[i]
		if c.Width == 0 && c.Content == "" {
			continue
		}
		buf = append(buf, vt.TextCell{Content: []byte(c.Content), Width: c.Width})
	}
	return buf
}
