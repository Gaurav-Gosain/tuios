package session

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	rangedMin      = 64 << 20
	rangedStep     = 16 << 20
	rangesPerLane  = 4
	rangedPartTag  = "ff"
	rangeSaveEvery = 100 * time.Millisecond
	rangeSaveBytes = 1 << 20
)

var errNoRanges = errors.New("the far side cannot take a file in ranges")

type byteRange struct {
	off, end int64
	done     atomic.Int64
}

func (r *byteRange) left() int64 { return r.end - r.off - r.done.Load() }

type rangeRecord struct {
	Off  int64 `json:"off"`
	End  int64 `json:"end"`
	Done int64 `json:"done"`
}

func restoreRanges(in map[string][]rangeRecord) map[string][]*byteRange {
	var out map[string][]*byteRange
	for to, rs := range in {
		var got []*byteRange
		at := int64(0)
		for _, r := range rs {
			if r.Off != at || r.End <= r.Off || r.Done < 0 || r.Done > r.End-r.Off {
				got = nil
				break
			}
			br := &byteRange{off: r.Off, end: r.End}
			br.done.Store(r.Done)
			got = append(got, br)
			at = r.End
		}
		if len(got) == 0 {
			continue
		}
		if out == nil {
			out = map[string][]*byteRange{}
		}
		out[to] = got
	}
	return out
}

func (m *transferManager) rangesWanted(j *transferJob, src, dst fileEnd, fc fileCopy) bool {
	if fc.size < rangedMin || j.opts.RateLimit > 0 || src.local() == dst.local() || m.d.federation == nil {
		return false
	}
	j.mu.Lock()
	no := j.noRanges
	j.mu.Unlock()
	if no {
		return false
	}
	return m.d.federation.BulkLanes(src.host+dst.host) > 1
}

func (j *transferJob) rangesOf(to string, size int64, lanes int) []*byteRange {
	j.mu.Lock()
	defer j.mu.Unlock()
	if rs := j.ranges[to]; len(rs) > 0 && rs[len(rs)-1].end == size {
		return rs
	}
	step := (max(size/int64(lanes*rangesPerLane), rangedStep) + 1<<20 - 1) &^ (1<<20 - 1)
	var rs []*byteRange
	for off := int64(0); off < size; off += step {
		rs = append(rs, &byteRange{off: off, end: min(off+step, size)})
	}
	if j.ranges == nil {
		j.ranges = map[string][]*byteRange{}
	}
	j.ranges[to] = rs
	return rs
}

func (j *transferJob) dropRanges(to string, none bool) {
	j.mu.Lock()
	delete(j.ranges, to)
	if none {
		j.noRanges = true
	}
	j.mu.Unlock()
}

func (m *transferManager) copyRanges(ctx context.Context, j *transferJob, src, dst fileEnd, fc fileCopy) (string, bool, string, error) {
	lanes := m.d.federation.BulkLanes(src.host + dst.host)
	id := j.id + rangedPartTag
	rs := j.rangesOf(fc.to, fc.size, lanes)
	part, err := dst.partSize(ctx, fc.to, id)
	if err != nil {
		return "", false, "", err
	}
	var start int64
	for _, r := range rs {
		if part == 0 {
			r.done.Store(0)
		}
		start += r.done.Load()
	}
	if start > 0 {
		j.set(func(j *transferJob) {
			j.resumedAt = fc.base + start
			j.resumes++
		})
		LogBasic("Transfer %s resumes %s with %d of %d bytes in place", j.id, fc.from, start, fc.size)
	}
	j.set(func(j *transferJob) {
		j.current, j.curBase, j.curSize = fc.rel, fc.base, fc.size
	})
	j.done.Store(fc.base + start)
	j.sample()

	srcHash := make(chan hashResult, 1)
	go func() {
		hctx, cancel := context.WithTimeout(ctx, transferHashTimeout)
		defer cancel()
		sum, err := src.hash(hctx, fc.from, 0, -1)
		srcHash <- hashResult{sum, err}
	}()

	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	saved := make(chan struct{})
	go m.saveRanges(rctx, j, rs, saved)
	var todo []*byteRange
	for _, r := range rs {
		if r.left() > 0 {
			todo = append(todo, r)
		}
	}
	errs := make([]error, lanes)
	var next atomic.Int64
	var wg sync.WaitGroup
	for lane := range min(lanes, len(todo)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(todo) || rctx.Err() != nil {
					return
				}
				if err := m.copyRange(rctx, j, src, dst, fc, id, lane, todo[i]); err != nil {
					errs[lane] = err
					cancel()
					return
				}
			}
		})
	}
	wg.Wait()
	cancel()
	<-saved
	if err := ctx.Err(); err != nil {
		return "", false, "", err
	}
	for _, err := range errs {
		if errors.Is(err, errNoRanges) {
			j.dropRanges(fc.to, true)
			_ = dst.abort(ctx, fc.to, id)
			return "", false, "", errNoRanges
		}
	}
	for _, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return "", false, "", err
		}
	}
	if err := errors.Join(errs...); err != nil {
		return "", false, "", err
	}
	got, skipped, sum, err := m.finishFile(ctx, j, src, dst, fc, id, "", "", srcHash)
	if err == nil {
		j.dropRanges(fc.to, false)
	}
	return got, skipped, sum, err
}

func (m *transferManager) saveRanges(ctx context.Context, j *transferJob, rs []*byteRange, done chan<- struct{}) {
	defer close(done)
	t := time.NewTicker(rangeSaveEvery)
	defer t.Stop()
	sum := func() int64 {
		var n int64
		for _, r := range rs {
			n += r.done.Load()
		}
		return n
	}
	last := sum()
	for {
		select {
		case <-ctx.Done():
			if sum() != last {
				m.saveSync(j, false)
			}
			return
		case <-t.C:
		}
		if now := sum(); now-last >= rangeSaveBytes {
			m.saveSync(j, false)
			last = now
		}
	}
}

func (m *transferManager) copyRange(ctx context.Context, j *transferJob, src, dst fileEnd, fc fileCopy, id string, lane int, r *byteRange) error {
	off := r.end - r.left()
	n := r.end - off
	ack := func(k int64) {
		r.done.Add(k)
		j.ack(k)
	}
	squeeze := j.compressionWanted() && compressibleName(fc.from)
	in, err := src.openReadRange(ctx, fc.from, off, n, lane, squeeze)
	if err != nil {
		return err
	}
	if fc.srcMTime > 0 && (in.size != fc.size || in.mtime != fc.srcMTime) {
		_ = in.Close()
		return permanent(ErrVerbSourceChanged, echoName(fc.from)+" changed while it was copied. Copy it again when it is not being written.")
	}
	zOut := false
	if f, ok := in.r.(*os.File); ok && squeeze && !dst.local() {
		zOut = compressibleFile(f, fc.from, n, off)
	}
	w, finish, err := dst.openWriteRange(ctx, fc.to, id, off, n, lane, zOut, ack)
	if err != nil {
		_ = in.Close()
		var ve *VerbCallError
		if errors.As(err, &ve) && ve.Code == ErrVerbInvalidParams {
			return errNoRanges
		}
		return err
	}
	stop := context.AfterFunc(ctx, func() {
		_ = in.Close()
		_ = w.Close()
	})
	var out io.Writer = w
	var fw interface {
		io.Writer
		Close() error
	}
	if zOut {
		f := getFlateWriter(w)
		fw, out = f, f
		defer putFlateWriter(f)
	}
	pw := &progressWriter{w: out, j: j, m: m, ctx: ctx}
	k, cerr := io.CopyBuffer(pw, io.LimitReader(in, n), make([]byte, 256<<10))
	if cerr == nil && fw != nil {
		cerr = fw.Close()
	}
	if cerr == nil && k < n {
		cerr = io.ErrUnexpectedEOF
	}
	stop()
	_ = in.Close()
	if cerr != nil {
		_ = w.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return cerr
	}
	return finish()
}

func (e fileEnd) openReadRange(ctx context.Context, path string, off, length int64, lane int, compress bool) (*readStream, error) {
	if e.local() {
		return e.openRead(ctx, path, off, false)
	}
	c, err := e.dialLane(ctx, lane)
	if err != nil {
		return nil, err
	}
	c.count(e.wire)
	params := map[string]any{"path": path, "mode": "read", "offset": off, "length": length}
	if e.copyRoot != "" {
		params["copy_root"] = e.copyRoot
	}
	if compress {
		params["compress"] = "auto"
	}
	raw, err := c.call(ctx, "open-file-stream", params, 30*time.Second)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	var r struct {
		Size       int64 `json:"size"`
		MTime      int64 `json:"mtime"`
		Compressed bool  `json:"compressed"`
	}
	if err := jsonx.Unmarshal(raw, &r); err != nil {
		_ = c.Close()
		return nil, err
	}
	s := &readStream{r: c.br, size: r.Size, mtime: r.MTime, compressed: r.Compressed, trailer: func() (string, error) { return "", nil }, close: c.Close}
	if r.Compressed {
		s.r = getFlateReader(c.br)
	}
	return s, nil
}

func (e fileEnd) openWriteRange(ctx context.Context, path, id string, off, length int64, lane int, compress bool, ack func(int64)) (io.WriteCloser, func() error, error) {
	if !e.local() {
		c, err := e.dialLane(ctx, lane)
		if err != nil {
			return nil, nil, err
		}
		c.count(e.wire)
		params := map[string]any{"path": path, "mode": "range", "offset": off, "length": length, "part_id": id, "progress": true}
		if e.hold != "" {
			params["hold"] = e.hold
		}
		if compress {
			params["compress"] = true
		}
		if _, err := c.call(ctx, "open-file-stream", params, 30*time.Second); err != nil {
			_ = c.Close()
			return nil, nil, err
		}
		return c, e.writeReplies(ctx, c, ack, off+length), nil
	}
	fsys, err := e.copyFS(path, id)
	if err != nil {
		return nil, nil, err
	}
	defer fsys.Close()
	dir := filepath.Dir(path)
	if fi, err := fsys.Stat(fsys.confineDir(dir)); err != nil || !fi.IsDir() {
		if err == nil {
			err = &fs.PathError{Op: "write", Path: dir, Err: fs.ErrNotExist}
		}
		return nil, nil, err
	}
	if verr := e.d.heldAgainst(path, e.hold); verr != nil {
		return nil, nil, callError(verr)
	}
	part := fsys.partName(path, id)
	release, verr := e.d.claimLinkWrite(e.gate, fsys.confine(path), part, 0, length)
	if verr != nil {
		return nil, nil, callError(verr)
	}
	f, err := openPart(fsys, part)
	if err != nil {
		release()
		return nil, nil, err
	}
	w := &partWriter{File: f, release: release, ack: ack}
	e.d.transfers.parts.note(filepath.Dir(part))
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		_ = w.Close()
		return nil, nil, err
	}
	return w, func() error {
		if err := syncData(f); err != nil {
			_ = w.Close()
			return err
		}
		return w.Close()
	}, nil
}
