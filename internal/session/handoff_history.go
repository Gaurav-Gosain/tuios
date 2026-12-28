package session

import (
	"bytes"
	"compress/flate"
	"encoding/gob"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

const historyPageRows = maxHistoryPage
const historyPageBytes = 8 << 20

type handoffHistory struct {
	Pages               []handoffHistoryPage
	Marks               []vt.SemanticMarker
	MainWraps, MainPads []bool
}

type handoffHistoryPage struct {
	First, End int64
	Offset     int64
	Size       int
	CRC        uint32
}

type historyStore struct {
	file          *os.File
	start, budget int64
	deadline      time.Time
	used          atomic.Int64
}

func historyBudget() int64 {
	limit := max(0, debug.SetMemoryLimit(-1)-int64(heapInuse()))
	if m, ok := readMemory(); ok {
		limit = min(limit, max(0, m.available-min(memoryLowBytes, m.total/10)))
	}
	if group, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		if name, ok := strings.CutPrefix(strings.TrimSpace(string(group)), "0::/"); ok {
			limit = min(limit, historyHeadroom("/sys/fs/cgroup", name))
		}
	}
	return limit / 4
}

func historyHeadroom(root, group string) int64 {
	limit := int64(math.MaxInt64)
	for dir := filepath.Join(root, group); strings.HasPrefix(dir, root+"/"); dir = filepath.Dir(dir) {
		raw, err := os.ReadFile(filepath.Join(dir, "memory.max"))
		if err != nil {
			continue
		}
		ceiling, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
		if err != nil || ceiling < 0 {
			continue
		}
		raw, err = os.ReadFile(filepath.Join(dir, "memory.current"))
		if err != nil {
			continue
		}
		if used, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && used >= 0 {
			limit = min(limit, max(0, ceiling-used-min(ceiling/4, 256<<20)))
		}
	}
	return limit
}

func historyOffset(sessions, panes int) int64 {
	return int64(len(handoffMagic)) + int64(sessions+panes+3)*(handoffMaxRecord+5)
}

func newHistoryStore(f *os.File, sessions, panes int) *historyStore {
	return &historyStore{file: f, start: historyOffset(sessions, panes), budget: historyBudget()}
}

func (r *handoffRun) stageHistories() map[*PTY]stagedHistory {
	sessions := r.d.manager.AllSessions()
	var panes []*PTY
	for _, sess := range sessions {
		panes = append(panes, sess.allPTYs()...)
	}
	r.history = newHistoryStore(r.file, len(sessions), len(panes)+8)
	r.history.deadline = time.Now().Add(handoffQuiesceTimeout)
	staged := make([]stagedHistory, len(panes))
	_ = forEachBounded(len(panes), 4, func(i int) error {
		staged[i] = r.history.stage(panes[i])
		return nil
	})
	byPane := make(map[*PTY]stagedHistory, len(panes))
	for i, p := range panes {
		byPane[p] = staged[i]
	}
	return byPane
}

type historySpan struct {
	base, end int64
	epoch     uint64
	resizes   int64
}

func (p *PTY) historySpan() historySpan {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return p.historySpanLocked()
}

func (p *PTY) historySpanLocked() historySpan {
	t := p.terminal
	if t == nil {
		return historySpan{}
	}
	base, numbered := t.ScrollbackBase()
	epoch := t.ScrollbackEpoch()
	if !numbered {
		epoch = t.ScrollbackGeneration()
	}
	return historySpan{base, base + int64(max(t.ScrollbackLen()-handoffHistoryRows, 0)), epoch, p.vtResizes}
}

type stagedHistory struct {
	span  historySpan
	pages []handoffHistoryPage
}

func (s *historyStore) stage(p *PTY) stagedHistory {
	span := p.historySpan()
	return stagedHistory{span, s.capture(p, span, span.base)}
}

func (s *historyStore) capture(p *PTY, span historySpan, first int64) []handoffHistoryPage {
	var pages []handoffHistoryPage
	var buf bytes.Buffer
	var z *flate.Writer
	take := historyPageRows
	for end := span.end; end > first && s.used.Load() < s.budget; {
		if !s.deadline.IsZero() && time.Now().After(s.deadline) {
			break
		}
		p.terminalMu.RLock()
		now := p.historySpanLocked()
		if p.terminal != nil {
			take = min(take, max(1, (256<<10)/max(p.terminal.Width(), 1)))
		}
		from := max(first, now.base, end-int64(take))
		if now.epoch != span.epoch || now.resizes != span.resizes || from >= end || end > now.end {
			p.terminalMu.RUnlock()
			break
		}
		page, finish := snapshot.CaptureHistoryRange(p.terminal, int(from-now.base), int(end-now.base))
		p.terminalMu.RUnlock()
		finish()
		if page.Len() != int(end-from) {
			break
		}
		buf.Reset()
		if z == nil {
			z, _ = flate.NewWriter(&buf, flate.BestSpeed)
		} else {
			z.Reset(&buf)
		}
		if err := gob.NewEncoder(z).Encode(page); err != nil || z.Close() != nil {
			break
		}
		if buf.Len() > historyPageBytes {
			if take == 1 {
				break
			}
			take /= 2
			continue
		}
		n := int64(buf.Len())
		off := s.used.Load()
		for off+n <= s.budget && !s.used.CompareAndSwap(off, off+n) {
			off = s.used.Load()
		}
		if off+n > s.budget {
			break
		}
		if _, err := s.file.WriteAt(buf.Bytes(), s.start+off); err != nil {
			break
		}
		pages = append(pages, handoffHistoryPage{from, end, s.start + off, buf.Len(), crc32.ChecksumIEEE(buf.Bytes())})
		end = from
	}
	return pages
}

func (s *historyStore) finish(p *PTY, old stagedHistory) *handoffHistory {
	span := p.historySpan()
	var h handoffHistory
	p.terminalMu.RLock()
	if e, ok := p.terminal.(*vt.Emulator); ok && e.IsAltScreen() {
		h.MainWraps, h.MainPads = e.MainWraps()
	}
	p.terminalMu.RUnlock()
	if span.base == span.end && len(h.MainWraps) == 0 {
		return nil
	}
	if old.span.epoch != span.epoch || old.span.resizes != span.resizes ||
		old.span.end > span.end || old.span.end <= span.base || old.span.base > span.base {
		old = stagedHistory{span: span, pages: s.capture(p, span, span.base)}
	}
	pages := old.pages
	for len(pages) > 0 && pages[len(pages)-1].End <= span.base {
		pages = pages[:len(pages)-1]
	}
	if span.end > old.span.end {
		delta := s.capture(p, span, old.span.end)
		if len(delta) == 0 || delta[len(delta)-1].First != old.span.end {
			pages = nil
		}
		pages = append(delta, pages...)
	}
	if len(pages) == 0 && len(h.MainWraps) == 0 {
		return nil
	}
	slices.Reverse(pages)
	h.Pages = pages
	if len(pages) > 0 && p.marks != nil {
		h.Marks = p.marks.All()
	}
	return &h
}

func (page handoffHistoryPage) read(f io.ReaderAt) *snapshot.HistoryPage {
	if page.Size <= 0 || page.Size > historyPageBytes || page.Offset < 0 || page.End <= page.First || page.End-page.First > historyPageRows {
		return nil
	}
	b := make([]byte, page.Size)
	if _, err := f.ReadAt(b, page.Offset); err != nil || crc32.ChecksumIEEE(b) != page.CRC {
		return nil
	}
	z := flate.NewReader(bytes.NewReader(b))
	defer z.Close()
	var data snapshot.HistoryPage
	if gob.NewDecoder(io.LimitReader(z, handoffMaxRecord)).Decode(&data) != nil || data.First != page.First || data.Len() != int(page.End-page.First) {
		return nil
	}
	return &data
}

func (p *handoffPane) restoreHistory(f io.ReaderAt, t vt.Terminal, lines int, deadline time.Time) {
	st, h := p.State, p.History
	if h == nil || st == nil || len(h.Pages) == 0 {
		return
	}
	end := st.ScrollbackBase + int64(st.ScrollbackLen-handoffHistoryRows)
	first := st.ScrollbackBase + int64(max(0, st.ScrollbackLen-lines))
	if first >= end {
		return
	}
	next := max(first, h.Pages[0].First)
	for _, page := range h.Pages {
		if page.End <= first {
			continue
		}
		if time.Now().After(deadline) || page.First > next || page.End <= next || page.End > end {
			t.ClearScrollback()
			return
		}
		data := page.read(f)
		if data == nil || data.AppendTo(t, int(next-page.First)) != nil {
			t.ClearScrollback()
			return
		}
		next = page.End
	}
	if next != end {
		t.ClearScrollback()
		return
	}
	added := t.ScrollbackLen()
	t.SetScrollbackBase(end - int64(added))
	p.Live.Marks = nil
	for _, m := range h.Marks {
		m.AbsLine -= st.ScrollbackLen - handoffHistoryRows - added
		if m.AbsLine >= 0 {
			p.Live.Marks = append(p.Live.Marks, m)
		}
	}
	sh := &p.Live.Shell
	sh.StartedLine += added
	sh.PromptLine += added
	sh.ExpectingLine += added
	sh.PromptTop += added
	sh.StartedPrompt += added
	for i := range sh.History {
		sh.History[i].PromptOrigin += added
	}
}

func (p *handoffPane) applyState(t vt.Terminal) {
	ApplyTerminalState(t, p.State)
	if h := p.History; h != nil && len(h.MainWraps) > 0 {
		if e, ok := t.(*vt.Emulator); ok {
			e.RestoreMainWraps(h.MainWraps, h.MainPads)
		}
	}
}
