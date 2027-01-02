package terminal

import (
	"sync"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt/snapshot"
)

// HistoryFetch reads up to max history lines before line number before from
// the daemon. A nil page says the daemon does not number the pane's history.
type HistoryFetch func(before int64, max int) (*snapshot.HistoryPage, error)

const (
	historyPageLines = 256
	maxHistoryPages  = 64
	maxDecodedPages  = 4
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
	snapshots   uint64

	pages  map[int64]*historyPage
	used   []int64
	failed map[int64]time.Time
	gen    uint64

	wanted   []wantedPage
	reading  bool
	awaiting bool
	inFlight int64
	drops    uint64
}

type pageRequest struct {
	wantedPage
	queued     bool
	gen, drops uint64
}

type wantedPage struct {
	idx        int64
	local      uint64
	generation uint64
}

type historyPage struct {
	generation uint64
	rows       *snapshot.HistoryRows
	lines      []uv.Line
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
	if r.fetch != nil {
		r.dropPages()
		r.gen++
	}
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
	r.snapshots++
	if !numbered || epoch != r.epoch || base > r.daemonBase && base >= r.notedBase {
		r.dropPages()
	}
	r.notedBase = localBase
	if !numbered {
		r.known, r.lost = false, false
		return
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

func (r *remoteHistory) line(w *Window, n int64, local uint64) (line uv.Line, wrapped, padded, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, i := r.findLocked(n)
	if p == nil || i < 0 {
		if p == nil || p.generation != w.Terminal.ScrollbackGeneration()+r.snapshots {
			r.requestLocked(w, pageIndex(n), local)
		}
		return nil, false, false, false
	}
	if p.lines == nil {
		p.lines = make([]uv.Line, p.rows.Len())
	}
	if p.lines[i] == nil {
		p.lines[i] = p.rows.Read(i, &snapshot.RowBuffer{})
	}
	wrapped, padded = p.rows.Flags(i)
	return p.lines[i], wrapped, padded, true
}

func (r *remoteHistory) read(n int64, buf *snapshot.RowBuffer) (line uv.Line, wrapped, padded, ok bool) {
	r.mu.Lock()
	p, i := r.findLocked(n)
	r.mu.Unlock()
	if p == nil || i < 0 {
		return nil, false, false, false
	}
	wrapped, padded = p.rows.Flags(i)
	return p.rows.Read(i, buf), wrapped, padded, true
}

type searchPage struct {
	idx  int64
	rows *snapshot.HistoryRows
}

func (r *remoteHistory) search(first int64, from, end int, query string, caseSensitive bool, fn func(line, startCol, endCol int) bool) bool {
	if r == nil || from >= end {
		return true
	}
	wantLo := first + int64(from)
	wantHi := first + int64(end)
	var stackPages [maxHistoryPages]searchPage
	pages := stackPages[:0]
	r.mu.Lock()
	for idx, p := range r.pages {
		if p == nil || p.rows == nil || p.rows.Len() == 0 {
			continue
		}
		lo := max(wantLo, idx*historyPageLines, p.rows.First())
		hi := min(wantHi, (idx+1)*historyPageLines, p.rows.First()+int64(p.rows.Len()))
		if lo < hi {
			pages = append(pages, searchPage{idx: idx, rows: p.rows})
		}
	}
	r.mu.Unlock()
	if len(pages) == 0 {
		return true
	}
	for i := 1; i < len(pages); i++ {
		cur := pages[i]
		j := i - 1
		for j >= 0 && pages[j].idx > cur.idx {
			pages[j+1] = pages[j]
			j--
		}
		pages[j+1] = cur
	}
	searcher := snapshot.NewHistorySearcher(query, caseSensitive)
	for _, sp := range pages {
		lo := max(wantLo, sp.idx*historyPageLines, sp.rows.First())
		hi := min(wantHi, (sp.idx+1)*historyPageLines, sp.rows.First()+int64(sp.rows.Len()))
		rowFrom := int(lo - sp.rows.First())
		rowEnd := int(hi - sp.rows.First())
		baseIndex := int(sp.rows.First() - first)
		if !searcher.Search(sp.rows, rowFrom, rowEnd, baseIndex, fn) {
			return false
		}
	}
	return true
}

func (r *remoteHistory) findLocked(n int64) (*historyPage, int) {
	idx := pageIndex(n)
	p := r.pages[idx]
	if p == nil {
		return nil, -1
	}
	r.touchLocked(idx)
	i := int(n - p.rows.First())
	if i < 0 || i >= p.rows.Len() {
		return p, -1
	}
	return p, i
}

func (r *remoteHistory) held(first int64, n int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	held := 0
	for idx, p := range r.pages {
		lo := max(p.rows.First(), first, idx*historyPageLines)
		hi := min(p.rows.First()+int64(p.rows.Len()), first+int64(n), (idx+1)*historyPageLines)
		held += int(max(hi-lo, 0))
	}
	return held
}

func (r *remoteHistory) requestLocked(w *Window, idx int64, local uint64) {
	if r.fetch == nil || time.Since(r.failed[idx]) < historyRetry {
		return
	}
	if r.awaiting && r.inFlight == idx {
		return
	}
	for i, want := range r.wanted {
		if want.idx == idx {
			r.wanted = append(r.wanted[:i], r.wanted[i+1:]...)
			break
		}
	}
	r.wanted = append(r.wanted, wantedPage{idx: idx, local: local, generation: w.Terminal.ScrollbackGeneration() + r.snapshots})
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
		r.inFlight, r.awaiting = want.idx, true
		req := pageRequest{wantedPage: want, queued: true, gen: r.gen, drops: r.drops}
		fetch := r.fetch
		r.mu.Unlock()
		w.readHistoryPage(r, fetch, req)
	}
}

func (w *Window) readHistoryPage(r *remoteHistory, fetch HistoryFetch, want pageRequest) bool {
	page, err := fetch((want.idx+1)*historyPageLines, historyPageLines)
	var p *historyPage
	var local uint64
	held := false
	w.RLockIO()
	if w.Terminal != nil {
		held = true
		local = w.Terminal.ScrollbackEpoch()
		if err == nil && page != nil {
			rows, _ := page.Rows(w.Terminal)
			p = &historyPage{generation: want.generation, rows: rows}
		}
	}
	w.RUnlockIO()
	w.LockIO()
	if held && (w.Terminal == nil || w.Terminal.ScrollbackEpoch() != local) {
		held = false
	}
	r.mu.Lock()
	stale := !held || want.drops != r.drops || (local != want.local && !(r.known && local == r.localEpoch))
	if want.gen != r.gen && (err != nil || page == nil || page.Epoch != r.epoch) {
		stale = true
	}
	if want.queued {
		r.awaiting = false
	}
	switch {
	case stale:
	case err != nil:
		if r.failed == nil {
			r.failed = map[int64]time.Time{}
		}
		r.failed[want.idx] = time.Now()
	case page == nil:
		r.known, r.lost = false, false
		r.dropPages()
	default:
		if !r.known || page.Epoch != r.epoch {
			r.dropPages()
			r.epoch, r.daemonBase = page.Epoch, page.Base
		} else {
			r.daemonBase = max(r.daemonBase, page.Base)
		}
		r.known, r.lost, r.localEpoch = true, false, local
		r.keepLocked(want.idx, p)
	}
	r.gen++
	r.mu.Unlock()
	w.UnlockIO()

	w.wakeRenderer()
	if err != nil && !stale {
		time.AfterFunc(historyRetry+100*time.Millisecond, w.wakeRenderer)
	}
	return err == nil && !stale && page != nil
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
	if n := len(r.used); n > 0 && r.used[n-1] == idx {
		return
	}
	for i, u := range r.used {
		if u == idx {
			r.used = append(r.used[:i], r.used[i+1:]...)
			break
		}
	}
	r.used = append(r.used, idx)
	if n := len(r.used) - maxDecodedPages; n > 0 {
		if p := r.pages[r.used[n-1]]; p != nil {
			p.lines = nil
		}
	}
}

func (r *remoteHistory) dropPages() {
	r.pages, r.used, r.failed, r.wanted = nil, nil, nil, nil
	r.awaiting = false
	r.drops++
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

// LoadSearchHistory reads the newest missing pages that fit in the cache.
// Call it outside the update loop, without the I/O lock.
func (w *Window) LoadSearchHistory() {
	w.RLockIO()
	span := w.remoteLines()
	var generation uint64
	if span.n > 0 {
		generation = w.Terminal.ScrollbackGeneration()
	}
	w.RUnlockIO()
	if span.n == 0 {
		return
	}
	r := w.remote.Load()
	last := pageIndex(span.first + int64(span.n) - 1)
	for idx := last; idx >= pageIndex(span.first) && idx > last-maxHistoryPages; idx-- {
		r.mu.Lock()
		fetch := r.fetch
		stop := !r.known || r.localEpoch != span.local || pageIndex(r.daemonBase) > idx || fetch == nil || time.Since(r.failed[idx]) < historyRetry
		cached := r.holdsLocked(idx, span)
		if cached {
			r.touchLocked(idx)
		}
		req := pageRequest{
			wantedPage: wantedPage{idx: idx, local: span.local, generation: generation + r.snapshots},
			gen:        r.gen, drops: r.drops,
		}
		r.mu.Unlock()
		if stop {
			return
		}
		if !cached {
			if !w.readHistoryPage(r, fetch, req) {
				return
			}
		}
	}
}

func (r *remoteHistory) holdsLocked(idx int64, span remoteSpan) bool {
	p := r.pages[idx]
	if p == nil {
		return false
	}
	lo := max(idx*historyPageLines, span.first)
	hi := min((idx+1)*historyPageLines, span.first+int64(span.n))
	return p.rows.First() <= lo && p.rows.First()+int64(p.rows.Len()) >= hi
}
