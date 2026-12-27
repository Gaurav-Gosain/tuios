package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/linediff"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// Engine computes a worktree's diff in this process. git lists the changed
// files (git status, and git diff --raw for a base older than HEAD) and hands
// over the old side of each by object id. The new side is read from disk and
// the diff is linediff's. An Engine keeps the old blobs it read, by id, and
// the diff of each file with the size and times of the file it was made from,
// so a second read diffs again only the files that changed.
//
// One Engine serves one worktree. It is safe for concurrent use.
type Engine struct {
	mu    sync.Mutex
	cache lru
	names map[string]string
	limit readLimits
	gen   uint64
}

const (
	engineCacheMax = 32 << 20
	engineNameMax  = 1 << 16
	pageMaxLines   = 1 << 20
	binaryProbe    = 8000
	racyGap        = time.Second
)

// NewEngine returns an empty Engine.
func NewEngine() *Engine {
	return &Engine{cache: newLRU(engineCacheMax), names: map[string]string{}, limit: defaultReadLimits}
}

type fingerprint struct {
	size, mtime, ctime int64
	ino                uint64
	mode               string
}

type fileKey struct {
	oldPath  string
	oldOID   string
	oldMode  string
	ctxLines int
	maxLines int
	paged    bool
}

type cachedFile struct {
	key        fileKey
	fp         fingerprint
	readAt     time.Time
	file       File
	lines      int
	textLen    int
	script     *script
	countsOnly bool
	gen        atomic.Uint64
}

type change struct {
	path, oldPath string
	oldOID        string
	oldMode       string
	newMode       string
	untracked     bool
}

const zeroOID = "0000000000000000000000000000000000000000"

func isZeroOID(id string) bool { return strings.Trim(id, "0") == "" }

var errEngineFallback = errors.New("review: the in-process diff does not cover this worktree")

func engineFits(opt Options) bool {
	return opt.Tree == "" && opt.AgainstDir == "" && !gitstate.Find(opt.Dir).JJ
}

func (e *Engine) build(ctx context.Context, opt Options, lim Limits) (*Diff, error) {
	_, _, top, ok := gitstate.Locate(opt.Dir)
	if !ok {
		return nil, errEngineFallback
	}
	if _, err := os.Lstat(filepath.Join(top, ".gitmodules")); err == nil {
		return nil, errEngineFallback
	}
	work, err := openWorkTree(top)
	if err != nil {
		return nil, err
	}
	defer work.close()
	spec := pathspec(opt.Paths)
	st, err := git(ctx, top, nil, append([]string{"-c", "core.quotePath=false", "-c", "status.relativePaths=false", "status", "--porcelain=v2", "-z", "--branch", "--find-renames", "--untracked-files=all", "--ignore-submodules=dirty"}, spec...)...)
	if err != nil {
		return nil, err
	}
	head, entries, untracked, err := parseStatus(st)
	if err != nil {
		return nil, err
	}
	var changes []change
	switch {
	case opt.Base.From == "index":
		changes = indexChanges(entries)
	case opt.Base.SHA == head || (head == "" && opt.Base.Uncommitted):
		changes = headChanges(entries)
	default:
		raw, err := git(ctx, top, nil, append([]string{"-c", "core.quotePath=false", "diff", "--raw", "-z", "-M", "--no-color", "--no-ext-diff", "--no-relative", "--no-abbrev", opt.Base.SHA}, spec...)...)
		if err != nil {
			return nil, err
		}
		if changes, err = rawChanges(raw); err != nil {
			return nil, err
		}
	}
	for _, c := range changes {
		if c.oldMode == "160000" || c.newMode == "160000" {
			return nil, errEngineFallback
		}
	}
	if len(untracked) > 0 {
		tracked := make(map[string]struct{}, len(changes))
		for _, c := range changes {
			tracked[c.path] = struct{}{}
		}
		for _, p := range untracked {
			if _, ok := tracked[p]; ok {
				continue
			}
			changes = append(changes, change{path: p, untracked: true})
		}
	}

	sides, skipped, left, err := e.readSides(ctx, work, changes, opt.Context, lim.LinesPerFile, opt.Paged, opt.MaxUntracked)
	if err != nil {
		return nil, err
	}
	if err := e.checkAttrs(ctx, top, changes, sides); err != nil {
		return nil, err
	}
	if err := pairRenames(ctx, changes, sides); err != nil {
		return nil, err
	}

	order := make([]int, 0, len(changes))
	for i := range changes {
		if !sides[i].drop {
			order = append(order, i)
		}
	}
	sortx.SortFunc(order, func(a, b int) int { return strings.Compare(changes[a].path, changes[b].path) })
	if err := e.promoteCountsOnly(ctx, work, top, changes, sides, order, lim, left); err != nil {
		return nil, err
	}
	d := &Diff{Files: make([]File, 0, len(order)+len(skipped)), Base: opt.Base.Name, BaseSHA: opt.Base.SHA, Uncommitted: opt.Base.Uncommitted}
	e.mu.Lock()
	e.gen++
	gen := e.gen
	evictions := e.cache.fileEvictions
	e.mu.Unlock()
	total := 0
	cachedSeen := 0
	for _, i := range order {
		if err := ctx.Err(); err != nil {
			return nil, errfmt.Errorf("review diff: %w", err)
		}
		if sides[i].drop {
			continue
		}
		c := changes[i]
		countsOnly := len(d.Files) >= lim.Files || total > lim.Bytes
		f, lines, textLen, cached, err := e.fileDiff(ctx, c, &sides[i], opt.Context, lim.LinesPerFile, opt.Paged, countsOnly, gen)
		if err != nil {
			return nil, err
		}
		if cached {
			cachedSeen++
		}
		if f.Status == "" {
			continue
		}
		switch {
		case f.Skipped, f.Binary:
		case countsOnly:
			f.Truncated, f.Paged, f.Hunks = true, false, nil
			d.Truncated = true
		case f.Paged:
			total += 64 * len(f.Hunks)
		case lines > lim.LinesPerFile || textLen > lim.Bytes:
			f.Truncated, f.Hunks = true, nil
			d.Truncated = true
		default:
			total += textLen
		}
		d.Files = append(d.Files, f)
	}
	for _, p := range skipped {
		d.Files = append(d.Files, File{Path: p, Status: StatusUntracked, Skipped: true, SkipReason: skipUntracked, Hunks: []Hunk{}})
	}
	for _, f := range d.Files {
		d.Totals.Files++
		d.Totals.Added += f.Added
		d.Totals.Removed += f.Removed
	}
	if len(opt.Paths) == 0 {
		e.prune(gen, cachedSeen, evictions)
	}
	return d, nil
}

func nextSpaceField(s string) (field, rest string, ok bool) {
	i := strings.IndexByte(s, ' ')
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

func parseStatus(out string) (head string, entries []statusEntry, untracked []string, err error) {
	rest := out
	for len(rest) > 0 {
		nul := strings.IndexByte(rest, 0)
		var tok string
		if nul >= 0 {
			tok, rest = rest[:nul], rest[nul+1:]
		} else {
			tok, rest = rest, ""
		}
		if tok == "" {
			continue
		}
		switch tok[0] {
		case '#':
			if v, ok := strings.CutPrefix(tok, "# branch.oid "); ok && v != "(initial)" {
				head = v
			}
		case '?':
			untracked = append(untracked, tok[2:])
		case '!':
		case 'u':
			return "", nil, nil, errEngineFallback
		case '1', '2':
			var f [9]string
			rem := tok
			n := 8
			if tok[0] == '2' {
				n = 9
			}
			for k := range n {
				var ok bool
				f[k], rem, ok = nextSpaceField(rem)
				if !ok {
					return "", nil, nil, errfmt.Errorf("unexpected status line %q", tok)
				}
			}
			e := statusEntry{xy: f[1], sub: f[2], mH: f[3], mI: f[4], mW: f[5], hH: f[6], hI: f[7], path: rem}
			if tok[0] == '2' {
				if nul < 0 {
					return "", nil, nil, errfmt.Errorf("unexpected status line %q", tok)
				}
				if nul2 := strings.IndexByte(rest, 0); nul2 >= 0 {
					e.orig, rest = rest[:nul2], rest[nul2+1:]
				} else {
					e.orig, rest = rest, ""
				}
			}
			if e.sub[0] == 'S' {
				return "", nil, nil, errEngineFallback
			}
			entries = append(entries, e)
		default:
			return "", nil, nil, errfmt.Errorf("unexpected status line %q", tok)
		}
	}
	return head, entries, untracked, nil
}

type statusEntry struct {
	xy, sub, mH, mI, mW, hH, hI string
	path, orig                  string
}

func headChanges(entries []statusEntry) []change {
	out := make([]change, 0, len(entries))
	for _, e := range entries {
		c := change{path: e.path, oldOID: e.hH, oldMode: e.mH, newMode: e.mW}
		if e.orig != "" {
			c.oldPath = e.orig
		}
		out = append(out, c)
	}
	return out
}

func indexChanges(entries []statusEntry) []change {
	out := make([]change, 0, len(entries))
	for _, e := range entries {
		if e.xy[1] == '.' {
			continue
		}
		out = append(out, change{path: e.path, oldOID: e.hI, oldMode: e.mI, newMode: e.mW})
	}
	return out
}

func rawChanges(out string) ([]change, error) {
	tokens := strings.Split(out, "\x00")
	var changes []change
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "" {
			continue
		}
		if tok[0] != ':' {
			return nil, errfmt.Errorf("unexpected raw diff line %q", tok)
		}
		f := strings.Fields(tok)
		if len(f) < 5 || i+1 >= len(tokens) {
			return nil, errfmt.Errorf("unexpected raw diff line %q", tok)
		}
		c := change{oldMode: strings.TrimPrefix(f[0], ":"), newMode: f[1], oldOID: f[2]}
		switch f[4][0] {
		case 'R', 'C':
			if i+2 >= len(tokens) {
				return nil, errfmt.Errorf("unexpected raw diff line %q", tok)
			}
			c.oldPath, c.path = tokens[i+1], tokens[i+2]
			i += 2
			if f[4][0] == 'C' {
				c.oldPath, c.oldOID, c.oldMode = "", zeroOID, "000000"
			}
		case 'U':
			return nil, errEngineFallback
		default:
			c.path = tokens[i+1]
			i++
		}
		changes = append(changes, c)
	}
	return changes, nil
}

type side struct {
	old, new     []byte
	oldOK, newOK bool
	newMode      string
	fp           fingerprint
	cached       *cachedFile
	drop         bool
	binary       bool
	skip         string
	readAt       time.Time
}

func makeFileKey(c change, ctxLines, maxLines int, paged bool) fileKey {
	return fileKey{
		oldPath:  c.oldPath,
		oldOID:   c.oldOID,
		oldMode:  c.oldMode,
		ctxLines: ctxLines,
		maxLines: maxLines,
		paged:    paged,
	}
}

func (e *Engine) readSides(ctx context.Context, work *workTree, changes []change, ctxLines, maxLines int, paged bool, maxUntracked int64) ([]side, []string, int64, error) {
	sides := make([]side, len(changes))
	var skipped []string
	now := time.Now()
	left := e.limit.total
	var want []string
	newUntracked, cachedDeleted := 0, 0
	e.mu.Lock()
	for i, c := range changes {
		s := &sides[i]
		s.readAt = now
		s.fp, s.newOK = work.stat(c.path)
		if c.untracked && maxUntracked > 0 && s.newOK && s.fp.mode != linkMode && s.fp.size > maxUntracked {
			s.drop = true
			skipped = append(skipped, c.path)
			continue
		}
		s.newMode = c.newMode
		if c.untracked || s.newMode == "" || isZeroMode(s.newMode) {
			s.newMode = s.fp.mode
		}
		if !s.newOK {
			s.newMode = ""
		}
		if cf := e.file(c.path); cf != nil && cf.fp == s.fp && cf.key == makeFileKey(c, ctxLines, maxLines, paged) && (!s.newOK || cf.readAt.Sub(time.Unix(0, s.fp.mtime)) > racyGap) {
			s.cached = cf
			if isCachedRenameDeletion(c, *s) {
				cachedDeleted++
			}
			continue
		}
		if c.untracked && s.newOK {
			newUntracked++
		}
	}
	if newUntracked > 0 && cachedDeleted > 0 && cachedDeleted <= renamePairsMax {
		for i, c := range changes {
			s := &sides[i]
			if isCachedRenameDeletion(c, *s) {
				s.cached = nil
			}
		}
	}
	for i, c := range changes {
		s := &sides[i]
		if s.drop || s.cached != nil {
			continue
		}
		if s.newOK && s.newMode != linkMode {
			if s.fp.size > e.limit.side || s.fp.size > left {
				s.skip = e.limit.overSize(s.fp.size)
				continue
			}
			left -= s.fp.size
		}
		if !isZeroOID(c.oldOID) {
			if e.large(c.oldOID) {
				s.skip = skipSize
				continue
			}
			if b, ok := e.blob(c.oldOID); ok {
				s.old, s.oldOK = b, true
			} else if !slices.Contains(want, c.oldOID) {
				want = append(want, c.oldOID)
			}
		}
	}
	e.mu.Unlock()
	if len(want) > 0 {
		lim := e.limit
		lim.total = left
		got, err := catBatch(ctx, work.top, want, lim)
		if err != nil {
			return nil, nil, 0, err
		}
		left = got.left
		e.mu.Lock()
		e.keep(got)
		e.mu.Unlock()
		for i, c := range changes {
			s := &sides[i]
			if s.drop || s.cached != nil || s.skip != "" || s.oldOK {
				continue
			}
			if b, ok := got.blobs[c.oldOID]; ok {
				s.old, s.oldOK = b, true
			} else if size, ok := got.over[c.oldOID]; ok {
				s.skip = e.limit.overSize(size)
			}
		}
	}
	for i, c := range changes {
		s := &sides[i]
		if s.drop || s.cached != nil {
			continue
		}
		if err := e.loadNewSide(ctx, work, c, s); err != nil {
			return nil, nil, 0, err
		}
	}
	return sides, skipped, left, nil
}

func (e *Engine) loadNewSide(ctx context.Context, work *workTree, c change, s *side) error {
	if s.skip != "" {
		s.oldOK = !isZeroOID(c.oldOID)
		return nil
	}
	if !isZeroOID(c.oldOID) && !s.oldOK {
		return errfmt.Errorf("git cat-file: object %s of %s is missing", c.oldOID, c.path)
	}
	if err := ctx.Err(); err != nil {
		return errfmt.Errorf("review diff: %w", err)
	}
	if s.newOK {
		b, err := work.read(c.path, s.newMode, e.limit.side)
		switch {
		case errors.Is(err, errTooLarge):
			s.skip, s.old = skipSize, nil
			return nil
		case err != nil:
			s.newOK = false
		default:
			s.new = b
		}
	}
	s.binary = isBinary(s.old) || isBinary(s.new)
	if !s.binary && (e.limit.tooManyLines(s.old) || e.limit.tooManyLines(s.new)) {
		s.skip, s.old, s.new = skipLines, nil, nil
		return nil
	}
	if s.newOK && s.oldOK && !s.binary && bytes.Equal(s.old, s.new) && s.newMode == c.oldMode && c.oldPath == "" {
		s.drop = true
	}
	if !s.newOK && isZeroOID(c.oldOID) {
		s.drop = true
	}
	return nil
}

func (e *Engine) promoteCountsOnly(ctx context.Context, work *workTree, top string, changes []change, sides []side, order []int, lim Limits, left int64) error {
	var promote []int
	total := 0
	for k, i := range order {
		if k >= lim.Files || total > lim.Bytes {
			break
		}
		cf := sides[i].cached
		if cf == nil {
			continue
		}
		if cf.countsOnly {
			promote = append(promote, i)
			continue
		}
		switch {
		case cf.file.Skipped, cf.file.Binary:
		case cf.file.Paged:
			total += 64 * len(cf.file.Hunks)
		case cf.lines > lim.LinesPerFile || cf.textLen > lim.Bytes:
		default:
			total += cf.textLen
		}
	}
	if len(promote) == 0 {
		return nil
	}
	var want []string
	e.mu.Lock()
	for _, i := range promote {
		c, s := changes[i], &sides[i]
		s.cached = nil
		if s.newOK && s.newMode != linkMode {
			if s.fp.size > e.limit.side || s.fp.size > left {
				s.skip = e.limit.overSize(s.fp.size)
				continue
			}
			left -= s.fp.size
		}
		if !isZeroOID(c.oldOID) {
			if e.large(c.oldOID) {
				s.skip = skipSize
				continue
			}
			if b, ok := e.blob(c.oldOID); ok {
				s.old, s.oldOK = b, true
			} else if !slices.Contains(want, c.oldOID) {
				want = append(want, c.oldOID)
			}
		}
	}
	e.mu.Unlock()
	if len(want) > 0 {
		lim := e.limit
		lim.total = left
		got, err := catBatch(ctx, work.top, want, lim)
		if err != nil {
			return err
		}
		e.mu.Lock()
		e.keep(got)
		e.mu.Unlock()
		for _, i := range promote {
			c, s := changes[i], &sides[i]
			if s.skip != "" || s.oldOK {
				continue
			}
			if b, ok := got.blobs[c.oldOID]; ok {
				s.old, s.oldOK = b, true
			} else if size, ok := got.over[c.oldOID]; ok {
				s.skip = e.limit.overSize(size)
			}
		}
	}
	var pChanges []change
	var pSides []side
	for _, i := range promote {
		if err := e.loadNewSide(ctx, work, changes[i], &sides[i]); err != nil {
			return err
		}
		pChanges = append(pChanges, changes[i])
		pSides = append(pSides, sides[i])
	}
	if err := e.checkAttrs(ctx, top, pChanges, pSides); err != nil {
		return err
	}
	for k, i := range promote {
		sides[i] = pSides[k]
	}
	return nil
}

func isZeroMode(m string) bool { return strings.Trim(m, "0") == "" }

func isBinary(b []byte) bool {
	return bytes.IndexByte(b[:min(len(b), binaryProbe)], 0) >= 0
}

func (e *Engine) putBlob(id string, b []byte) {
	e.cache.put("b"+id, lruItem{size: len(b) + 64, blob: b})
}

func (e *Engine) blob(id string) ([]byte, bool) {
	it := e.cache.get("b" + id)
	if it == nil {
		return nil, false
	}
	return it.blob, true
}

func (e *Engine) large(id string) bool { return e.cache.get("x"+id) != nil }

func (e *Engine) keep(got blobSet) {
	for name, b := range got.blobs {
		e.putBlob(got.ids[name], b)
	}
	for name, size := range got.over {
		if size > e.limit.side {
			e.cache.put("x"+got.ids[name], lruItem{size: 128})
		}
	}
}

func (e *Engine) file(path string) *cachedFile {
	if it := e.cache.get("f" + path); it != nil {
		return it.file
	}
	return nil
}

// Bytes is about how much memory the Engine's caches hold.
func (e *Engine) Bytes() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cache.bytes
}

func (e *Engine) prune(gen uint64, cachedSeen int, evictionsBefore uint64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cache.files <= cachedSeen && e.cache.fileEvictions == evictionsBefore {
		return
	}
	for key, el := range e.cache.byKey {
		if it := el.Value.(*lruItem); it.file != nil && it.file.gen.Load() != gen {
			e.cache.remove(key)
		}
	}
}

func (e *Engine) checkAttrs(ctx context.Context, top string, changes []change, sides []side) error {
	var paths []string
	crlf := false
	for i, c := range changes {
		if sides[i].cached == nil && !sides[i].drop {
			paths = append(paths, c.path)
			crlf = crlf || bytes.Contains(sides[i].new, []byte("\r\n"))
		}
	}
	if len(paths) == 0 {
		return nil
	}
	cmd := repoGit(ctx, top, "check-attr", "-z", "--stdin", "diff", "filter", "text", "eol", "ident", "working-tree-encoding")
	cmd.Env = gitEnv(cmd.Env, nil)
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	out, err := cmd.Output()
	if err != nil {
		return errfmt.Errorf("git check-attr: %w", err)
	}
	idx := map[string]int{}
	for i, c := range changes {
		idx[c.path] = i
	}
	tokens := strings.Split(string(out), "\x00")
	for k := 0; k+2 < len(tokens); k += 3 {
		path, attr, val := tokens[k], tokens[k+1], tokens[k+2]
		i, ok := idx[path]
		if !ok || val == "unspecified" {
			continue
		}
		switch attr {
		case "diff":
			if val == "unset" {
				sides[i].binary = true
			}
		case "filter", "ident", "working-tree-encoding":
			if val != "unset" {
				return errEngineFallback
			}
		case "text", "eol":
			if val != "unset" && bytes.IndexByte(sides[i].new, '\r') >= 0 {
				return errEngineFallback
			}
		}
	}
	if crlf {
		if v, err := git(ctx, top, nil, "config", "--get", "core.autocrlf"); err == nil && strings.TrimSpace(v) != "false" && strings.TrimSpace(v) != "" {
			return errEngineFallback
		}
	}
	return nil
}

func (e *Engine) fileDiff(ctx context.Context, c change, s *side, ctxLines, maxLines int, paged, countsOnly bool, gen uint64) (File, int, int, bool, error) {
	if s.cached != nil {
		s.cached.gen.Store(gen)
		if countsOnly {
			f := s.cached.file
			if !f.Skipped {
				f.Hunks = nil
			} else {
				f.Hunks = []Hunk{}
			}
			return f, s.cached.lines, s.cached.textLen, true, nil
		}
		return cloneFile(s.cached.file), s.cached.lines, s.cached.textLen, true, nil
	}
	f := File{Path: c.path, OldPath: c.oldPath, oldMode: c.oldMode, newMode: s.newMode, Hunks: []Hunk{}}
	switch {
	case !s.oldOK && s.newOK:
		f.Status = StatusAdded
		if c.untracked {
			f.Status = StatusUntracked
		}
		f.oldMode = "000000"
	case s.oldOK && !s.newOK:
		f.Status = StatusDeleted
		f.newMode = "000000"
	case s.oldOK && s.newOK && c.oldPath != "":
		f.Status = StatusRenamed
	case s.oldOK && s.newOK:
		f.Status = StatusModified
	default:
		return File{}, 0, 0, false, nil
	}
	if s.skip != "" {
		f.Skipped, f.SkipReason = true, s.skip
		return f, 0, 0, false, nil
	}
	lines, textLen := 0, 0
	var sc *script
	switch {
	case s.binary:
		f.Binary = true
		f.Hunks = nil
	case countsOnly:
		added, removed, err := countDiff(ctx, s.old, s.new, s.oldOK, s.newOK, e.limit.time)
		if errors.Is(err, errTooSlow) {
			f.Skipped, f.SkipReason = true, skipSlow
		} else if err != nil {
			return File{}, 0, 0, false, err
		} else {
			f.Added, f.Removed = added, removed
			f.Hunks = nil
		}
	default:
		made, err := newScript(ctx, s.old, s.new, ctxLines, e.limit.time)
		if errors.Is(err, errTooSlow) {
			f.Skipped, f.SkipReason = true, skipSlow
		} else if err != nil {
			return File{}, 0, 0, false, err
		} else {
			sc = made
			f.Added, f.Removed, lines = sc.added, sc.removed, sc.lines
			switch {
			case maxLines <= 0 || lines <= maxLines:
				f.Hunks = sc.hunks(true)
				sc = nil
			case paged && lines <= pageMaxLines && sc.bytes <= engineCacheMax/8:
				f.Paged, f.Hunks = true, sc.hunks(false)
			default:
				f.Hunks, sc = nil, nil
			}
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					textLen += len(l.raw) + 2
				}
			}
		}
	}
	cached := false
	if s.newOK || s.oldOK || sc != nil {
		var cfFile File
		size := 256 + len(c.path)
		if countsOnly {
			cfFile = f
		} else {
			cfFile = cloneFile(f)
			size += textLen + 96*len(f.Hunks)
			if sc != nil {
				size += sc.bytes
			} else if len(f.Hunks) > 0 {
				size += 96 * lines
			}
		}
		e.mu.Lock()
		cf := &cachedFile{
			key:        makeFileKey(c, ctxLines, maxLines, paged),
			fp:         s.fp,
			readAt:     s.readAt,
			file:       cfFile,
			lines:      lines,
			textLen:    textLen,
			script:     sc,
			countsOnly: countsOnly && !f.Binary && !f.Skipped,
		}
		cf.gen.Store(gen)
		e.cache.put("f"+c.path, lruItem{size: size, file: cf})
		cached = e.cache.byKey["f"+c.path] != nil
		e.mu.Unlock()
	}
	return f, lines, textLen, cached, nil
}

func countBytesLines(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	b = bytes.TrimSuffix(b, []byte{'\n'})
	return bytes.Count(b, []byte{'\n'}) + 1
}

func trimCommonBytes(old, new []byte) (o, n []byte) {
	lim := min(len(old), len(new))
	pre := 0
	for pre < lim && old[pre] == new[pre] {
		pre++
	}
	if pre > 0 {
		cut := bytes.LastIndexByte(old[:pre], '\n') + 1
		if cut > 0 && cut < len(old) && cut < len(new) {
			old, new = old[cut:], new[cut:]
		}
	}
	oldNoNL := len(old) > 0 && old[len(old)-1] != '\n'
	newNoNL := len(new) > 0 && new[len(new)-1] != '\n'
	if oldNoNL == newNoNL {
		ol, nl := len(old), len(new)
		suf := 0
		lim = min(ol, nl)
		for suf < lim && old[ol-1-suf] == new[nl-1-suf] {
			suf++
		}
		if suf > 0 {
			if idx := bytes.IndexByte(old[ol-suf:], '\n'); idx >= 0 {
				if drop := suf - idx - 1; drop > 0 {
					old, new = old[:ol-drop], new[:nl-drop]
				}
			}
		}
	}
	return old, new
}

func transientLineKeys(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	s := unsafe.String(unsafe.SliceData(b), len(b))
	noNewline := s[len(s)-1] != '\n'
	if !noNewline {
		s = s[:len(s)-1]
	}
	lines := strings.Split(s, "\n")
	if noNewline {
		lines[len(lines)-1] += "\x00"
	}
	return lines
}

func countDiff(ctx context.Context, old, new []byte, oldOK, newOK bool, limit time.Duration) (added, removed int, err error) {
	if !oldOK {
		return countBytesLines(new), 0, nil
	}
	if !newOK {
		return 0, countBytesLines(old), nil
	}
	if bytes.Equal(old, new) {
		return 0, 0, nil
	}
	if len(old)+len(new) < 65536 || countBytesLines(old)+countBytesLines(new) <= 65533 {
		old, new = trimCommonBytes(old, new)
	}
	ka := transientLineKeys(old)
	kb := transientLineKeys(new)
	until := time.Now().Add(limit)
	removed, added, ok := linediff.ChangesCountUntil(ka, kb, func() bool { return ctx.Err() != nil || time.Now().After(until) })
	if err := ctx.Err(); err != nil {
		return 0, 0, errfmt.Errorf("review diff: %w", err)
	}
	if !ok {
		return 0, 0, errTooSlow
	}
	return added, removed, nil
}

func cloneFile(f File) File {
	if f.Hunks == nil {
		return f
	}
	hunks := make([]Hunk, len(f.Hunks))
	for i, h := range f.Hunks {
		h.Lines = slices.Clone(h.Lines)
		hunks[i] = h
	}
	f.Hunks = hunks
	return f
}

func textLines(b []byte) (lines, keys []string, noNewline bool) {
	if len(b) == 0 {
		return nil, nil, false
	}
	s := string(b)
	noNewline = s[len(s)-1] != '\n'
	s = strings.TrimSuffix(s, "\n")
	lines = strings.Split(s, "\n")
	keys = lines
	if noNewline {
		keys = slices.Clone(lines)
		keys[len(keys)-1] += "\x00"
	}
	return lines, keys, noNewline
}

type scriptPos struct{ i, j int32 }

type scriptSpan struct {
	start, n                       int
	aStart, aCount, bStart, bCount int
}

type script struct {
	a, b                  []string
	aNoNL, bNoNL          bool
	at                    []scriptPos
	spans                 []scriptSpan
	added, removed, lines int
	bytes                 int
}

var errTooSlow = errors.New("review: the file takes too long to compare")

func newScript(ctx context.Context, old, new []byte, ctxLines int, limit time.Duration) (*script, error) {
	a, ka, aNoNL := textLines(old)
	b, kb, bNoNL := textLines(new)
	until := time.Now().Add(limit)
	ra, rb, ok := linediff.ChangesUntil(ka, kb, func() bool { return ctx.Err() != nil || time.Now().After(until) })
	if err := ctx.Err(); err != nil {
		return nil, errfmt.Errorf("review diff: %w", err)
	}
	if !ok {
		return nil, errTooSlow
	}
	s := &script{a: a, b: b, aNoNL: aNoNL, bNoNL: bNoNL}
	ops := make([]linediff.Op, 0, max(len(a), len(b)))
	s.at = make([]scriptPos, 0, cap(ops))
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && ra[i]:
			ops = append(ops, linediff.Op{Op: '-'})
			s.at = append(s.at, scriptPos{int32(i), -1})
			s.removed++
			i++
		case j < len(b) && rb[j]:
			ops = append(ops, linediff.Op{Op: '+'})
			s.at = append(s.at, scriptPos{-1, int32(j)})
			s.added++
			j++
		default:
			ops = append(ops, linediff.Op{Op: ' '})
			s.at = append(s.at, scriptPos{int32(i), int32(j)})
			i++
			j++
		}
	}
	base := 0
	for _, h := range linediff.Hunks(ops, max(ctxLines, 0)) {
		start := base
		for k := range ops[base:] {
			if &ops[base+k] == &h.Ops[0] {
				start = base + k
				break
			}
		}
		base = start + len(h.Ops)
		s.spans = append(s.spans, scriptSpan{start, len(h.Ops), h.AStart, h.ACount, h.BStart, h.BCount})
		s.lines += len(h.Ops)
	}
	s.bytes = len(old) + len(new) + 16*(len(a)+len(b)) + 8*len(s.at) + 48*len(s.spans)
	return s, nil
}

func (s *script) hunks(withLines bool) []Hunk {
	hunks := make([]Hunk, 0, len(s.spans))
	for k, sp := range s.spans {
		hk := Hunk{OldStart: sp.aStart, OldLines: sp.aCount, NewStart: sp.bStart, NewLines: sp.bCount}
		if hk.OldLines == 0 {
			hk.OldStart--
		}
		if hk.NewLines == 0 {
			hk.NewStart--
		}
		hk.Header = hunkHeader(hk, funcLine(s.a, sp.aStart-1))
		if withLines {
			hk.Lines = s.slice(k, 0, sp.n)
		} else {
			hk.Rows = sp.n
		}
		hunks = append(hunks, hk)
	}
	return hunks
}

func (s *script) slice(k, from, to int) []Line {
	sp := s.spans[k]
	out := make([]Line, 0, to-from)
	for _, p := range s.at[sp.start+from : sp.start+to] {
		i, j := int(p.i), int(p.j)
		var ln Line
		switch {
		case j < 0:
			ln = Line{Op: OpDelete, Old: i + 1, raw: s.a[i], NoNewline: s.aNoNL && i == len(s.a)-1}
		case i < 0:
			ln = Line{Op: OpAdd, New: j + 1, raw: s.b[j], NoNewline: s.bNoNL && j == len(s.b)-1}
		default:
			ln = Line{Op: OpContext, Old: i + 1, New: j + 1, raw: s.a[i], NoNewline: s.aNoNL && i == len(s.a)-1}
		}
		ln.raw = strings.Clone(ln.raw)
		ln.Text = strings.TrimSuffix(ln.raw, "\r")
		out = append(out, ln)
	}
	return out
}

// Page reads count lines from line from of hunk hunk of path's paged diff,
// as the last Build with Paged set made it. ok is false when that Build did
// not page the file, when the Engine has dropped it since, or when the hunk
// there no longer has this header.
func (e *Engine) Page(path, header string, hunk, from, count int) (lines []Line, ok bool) {
	e.mu.Lock()
	cf := e.file(path)
	e.mu.Unlock()
	if cf == nil || cf.script == nil || hunk < 0 || hunk >= len(cf.file.Hunks) || cf.file.Hunks[hunk].Header != header {
		return nil, false
	}
	n := cf.script.spans[hunk].n
	from = min(max(from, 0), n)
	return cf.script.slice(hunk, from, min(from+max(count, 0), n)), true
}

func funcLine(a []string, before int) string {
	for i := min(before, len(a)) - 1; i >= 0; i-- {
		l := a[i]
		if l == "" {
			continue
		}
		if c := l[0]; c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			l = strings.TrimRight(l, " \t\r\f\v")
			if len(l) > 80 {
				l = l[:80]
			}
			return l
		}
	}
	return ""
}

func hunkHeader(h Hunk, fn string) string {
	var b strings.Builder
	b.WriteString("@@ -")
	b.WriteString(strconv.Itoa(h.OldStart))
	if h.OldLines != 1 {
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(h.OldLines))
	}
	b.WriteString(" +")
	b.WriteString(strconv.Itoa(h.NewStart))
	if h.NewLines != 1 {
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(h.NewLines))
	}
	b.WriteString(" @@")
	if fn != "" {
		b.WriteByte(' ')
		b.WriteString(fn)
	}
	return b.String()
}

// WorkStepDiff is StepDiff from the tree or commit from to the working files
// of dir, read in this process: the zero-context unified diff Origins reads,
// with no rename detection. e keeps the old blobs between calls; nil reads
// them every time.
func WorkStepDiff(ctx context.Context, dir, from string, paths []string, e *Engine) (string, error) {
	if e == nil {
		e = NewEngine()
	}
	_, _, top, ok := gitstate.Locate(dir)
	if !ok {
		return "", errEngineFallback
	}
	work, err := openWorkTree(top)
	if err != nil {
		return "", err
	}
	defer work.close()
	names := make([]string, 0, len(paths))
	var broken []string
	e.mu.Lock()
	olds := make([][]byte, len(paths))
	have := make([]bool, len(paths))
	large := make([]bool, len(paths))
	for i, p := range paths {
		name := from + ":" + p
		if id, ok := e.names[name]; ok {
			if id == "" {
				have[i] = true
				continue
			}
			if e.large(id) {
				large[i], have[i] = true, true
				continue
			}
			if b, ok := e.blob(id); ok {
				olds[i], have[i] = b, true
				continue
			}
		}
		if lineBreaks(p) {
			broken = append(broken, p)
			continue
		}
		names = append(names, name)
	}
	e.mu.Unlock()
	if len(names)+len(broken) > 0 {
		inTree, err := treeIDs(ctx, top, from, broken)
		if err != nil {
			return "", err
		}
		for _, id := range inTree {
			names = append(names, id)
		}
		got, err := catBatch(ctx, top, names, e.limit)
		if err != nil {
			return "", err
		}
		e.mu.Lock()
		if len(e.names) > engineNameMax {
			clear(e.names)
		}
		e.keep(got)
		for i, p := range paths {
			if have[i] {
				continue
			}
			name := from + ":" + p
			object := name
			if lineBreaks(p) {
				object = inTree[p]
			}
			e.names[name] = got.ids[object]
			olds[i] = got.blobs[object]
			_, large[i] = got.over[object]
			have[i] = true
		}
		e.mu.Unlock()
	}
	var out strings.Builder
	for i, p := range paths {
		if err := ctx.Err(); err != nil {
			return "", errfmt.Errorf("review diff: %w", err)
		}
		old := olds[i]
		fp, newOK := work.stat(p)
		var nb []byte
		if newOK {
			b, err := work.read(p, fp.mode, e.limit.side)
			if errors.Is(err, errTooLarge) {
				large[i] = true
			}
			if err != nil {
				newOK = false
			} else {
				nb = b
			}
		}
		if large[i] || e.limit.tooManyLines(old) || e.limit.tooManyLines(nb) {
			forgetFile(&out, p)
			continue
		}
		oldOK := old != nil || e.knownEmpty(from+":"+p)
		if !oldOK && !newOK || oldOK && newOK && bytes.Equal(old, nb) || isBinary(old) || isBinary(nb) {
			continue
		}
		sc, err := newScript(ctx, old, nb, 0, e.limit.time)
		if errors.Is(err, errTooSlow) {
			forgetFile(&out, p)
			continue
		}
		if err != nil {
			return "", err
		}
		aName, bName := stepName("a/", p), stepName("b/", p)
		fmt.Fprintf(&out, "diff --git %s %s\n", aName, bName)
		if oldOK {
			fmt.Fprintf(&out, "--- %s\n", aName)
		} else {
			out.WriteString("--- /dev/null\n")
		}
		if newOK {
			fmt.Fprintf(&out, "+++ %s\n", bName)
		} else {
			out.WriteString("+++ /dev/null\n")
		}
		for _, h := range sc.hunks(true) {
			fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
			for _, l := range h.Lines {
				switch l.Op {
				case OpAdd:
					out.WriteString("+")
					out.WriteString(l.raw)
					out.WriteByte('\n')
				case OpDelete:
					out.WriteString("-")
					out.WriteString(l.raw)
					out.WriteByte('\n')
				}
			}
		}
	}
	return out.String(), nil
}

func forgetFile(out *strings.Builder, p string) {
	a := stepName("a/", p)
	fmt.Fprintf(out, "diff --git %s %s\n--- %s\n+++ /dev/null\n", a, stepName("b/", p), a)
}

func (e *Engine) knownEmpty(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	id, ok := e.names[name]
	if !ok || id == "" {
		return false
	}
	b, ok := e.blob(id)
	return ok && len(b) == 0
}
