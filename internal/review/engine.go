package review

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/linediff"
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
}

const (
	engineCacheMax = 32 << 20
	engineNameMax  = 1 << 16
	pageMaxLines   = 1 << 20
	binaryProbe    = 8000
	racyGap        = time.Second
	renamePairsMax = 64
)

// NewEngine returns an empty Engine.
func NewEngine() *Engine {
	return &Engine{cache: newLRU(engineCacheMax), names: map[string]string{}}
}

type fingerprint struct {
	size, mtime, ctime int64
	ino                uint64
	mode               string
}

type cachedFile struct {
	key     string
	fp      fingerprint
	readAt  time.Time
	file    File
	lines   int
	textLen int
	script  *script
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
	tracked := map[string]bool{}
	for _, c := range changes {
		tracked[c.path] = true
	}
	var skipped []string
	for _, p := range untracked {
		if tracked[p] {
			continue
		}
		if opt.MaxUntracked > 0 {
			if fi, err := os.Lstat(filepath.Join(top, filepath.FromSlash(p))); err == nil && fi.Mode().IsRegular() && fi.Size() > opt.MaxUntracked {
				skipped = append(skipped, p)
				continue
			}
		}
		changes = append(changes, change{path: p, untracked: true})
	}

	sides, err := e.readSides(ctx, top, changes, opt.Context, lim.LinesPerFile, opt.Paged)
	if err != nil {
		return nil, err
	}
	if err := e.checkAttrs(ctx, top, changes, sides); err != nil {
		return nil, err
	}
	pairRenames(changes, sides)

	d := &Diff{Files: []File{}, Base: opt.Base.Name, BaseSHA: opt.Base.SHA, Uncommitted: opt.Base.Uncommitted}
	var order []int
	for i := range changes {
		if !sides[i].drop {
			order = append(order, i)
		}
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(changes[a].path, changes[b].path) })
	total := 0
	seen := map[string]bool{}
	for _, i := range order {
		c := changes[i]
		f, lines, textLen := e.fileDiff(c, &sides[i], opt.Context, lim.LinesPerFile, opt.Paged)
		seen[c.path] = true
		if f.Status == "" {
			continue
		}
		switch {
		case f.Binary:
		case len(d.Files) >= lim.Files || total > lim.Bytes:
			f.Truncated, f.Paged, f.Hunks = true, false, nil
			d.Truncated = true
		case f.Paged:
			total += 64 * len(f.Hunks)
		case lines > lim.LinesPerFile:
			f.Truncated, f.Hunks = true, nil
			d.Truncated = true
		default:
			total += textLen
		}
		d.Files = append(d.Files, f)
	}
	for _, p := range skipped {
		d.Files = append(d.Files, File{Path: p, Status: StatusUntracked, Skipped: true, Hunks: []Hunk{}})
	}
	for _, f := range d.Files {
		d.Totals.Files++
		d.Totals.Added += f.Added
		d.Totals.Removed += f.Removed
	}
	if len(opt.Paths) == 0 {
		e.prune(seen)
	}
	return d, nil
}

func parseStatus(out string) (head string, entries []statusEntry, untracked []string, err error) {
	tokens := strings.Split(out, "\x00")
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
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
			n := 9
			if tok[0] == '2' {
				n = 10
			}
			f := strings.SplitN(tok, " ", n)
			if len(f) < n {
				return "", nil, nil, errfmt.Errorf("unexpected status line %q", tok)
			}
			e := statusEntry{xy: f[1], sub: f[2], mH: f[3], mI: f[4], mW: f[5], hH: f[6], hI: f[7], path: f[n-1]}
			if tok[0] == '2' {
				if i+1 >= len(tokens) {
					return "", nil, nil, errfmt.Errorf("unexpected status line %q", tok)
				}
				i++
				e.orig = tokens[i]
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
	readAt       time.Time
}

func cacheKey(c change, ctxLines, maxLines int, paged bool) string {
	return c.path + "\x00" + c.oldPath + "\x00" + c.oldOID + "\x00" + c.oldMode + "\x00" + strconv.Itoa(ctxLines) + "\x00" + strconv.Itoa(maxLines) + "\x00" + strconv.FormatBool(paged)
}

func (e *Engine) readSides(ctx context.Context, top string, changes []change, ctxLines, maxLines int, paged bool) ([]side, error) {
	sides := make([]side, len(changes))
	now := time.Now()
	var want []string
	e.mu.Lock()
	for i, c := range changes {
		s := &sides[i]
		s.readAt = now
		s.fp, s.newOK = stat(filepath.Join(top, filepath.FromSlash(c.path)))
		s.newMode = c.newMode
		if c.untracked || s.newMode == "" || isZeroMode(s.newMode) {
			s.newMode = s.fp.mode
		}
		if !s.newOK {
			s.newMode = ""
		}
		if cf := e.file(c.path); cf != nil && cf.fp == s.fp && cf.key == cacheKey(c, ctxLines, maxLines, paged) && cf.readAt.Sub(time.Unix(0, s.fp.mtime)) > racyGap {
			s.cached = cf
			continue
		}
		if !isZeroOID(c.oldOID) {
			if _, ok := e.blob(c.oldOID); !ok && !slices.Contains(want, c.oldOID) {
				want = append(want, c.oldOID)
			}
		}
	}
	e.mu.Unlock()
	if len(want) > 0 {
		got, err := catBlobs(ctx, top, want)
		if err != nil {
			return nil, err
		}
		e.mu.Lock()
		for id, b := range got {
			e.putBlob(id, b)
		}
		e.mu.Unlock()
		for i, c := range changes {
			if sides[i].cached == nil {
				if b, ok := got[c.oldOID]; ok {
					sides[i].old, sides[i].oldOK = b, true
				}
			}
		}
	}
	e.mu.Lock()
	for i, c := range changes {
		s := &sides[i]
		if s.cached != nil || s.oldOK || isZeroOID(c.oldOID) {
			continue
		}
		s.old, s.oldOK = e.blob(c.oldOID)
	}
	e.mu.Unlock()
	for i, c := range changes {
		s := &sides[i]
		if s.cached != nil {
			continue
		}
		if !isZeroOID(c.oldOID) && !s.oldOK {
			return nil, errfmt.Errorf("git cat-file: object %s of %s is missing", c.oldOID, c.path)
		}
		if s.newOK {
			b, err := readSide(filepath.Join(top, filepath.FromSlash(c.path)), s.newMode)
			if err != nil {
				s.newOK = false
			} else {
				s.new = b
			}
		}
		s.binary = isBinary(s.old) || isBinary(s.new)
		if s.newOK && s.oldOK && !s.binary && bytes.Equal(s.old, s.new) && s.newMode == c.oldMode && c.oldPath == "" {
			s.drop = true
		}
		if !s.newOK && isZeroOID(c.oldOID) {
			s.drop = true
		}
	}
	return sides, nil
}

func isZeroMode(m string) bool { return strings.Trim(m, "0") == "" }

func stat(path string) (fingerprint, bool) {
	fi, err := os.Lstat(path)
	if err != nil {
		return fingerprint{}, false
	}
	fp := fingerprint{size: fi.Size(), mtime: fi.ModTime().UnixNano()}
	fillSys(&fp, fi)
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		fp.mode = "120000"
	case fi.Mode().IsRegular() && fi.Mode()&0o111 != 0:
		fp.mode = "100755"
	case fi.Mode().IsRegular():
		fp.mode = "100644"
	default:
		return fingerprint{}, false
	}
	return fp, true
}

func readSide(path, mode string) ([]byte, error) {
	if mode == "120000" {
		t, err := os.Readlink(path)
		return []byte(t), err
	}
	return os.ReadFile(path)
}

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

func (e *Engine) prune(seen map[string]bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for key := range e.cache.byKey {
		if p, ok := strings.CutPrefix(key, "f"); ok && !seen[p] {
			e.cache.remove(key)
		}
	}
}

func catBlobs(ctx context.Context, dir string, names []string) (map[string][]byte, error) {
	out, _, err := catBatch(ctx, dir, names)
	return out, err
}

func catBatch(ctx context.Context, dir string, names []string) (map[string][]byte, map[string]string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := repoGit(ctx, dir, "cat-file", "--batch")
	cmd.Env = gitEnv(cmd.Env, nil)
	var in bytes.Buffer
	for _, n := range names {
		in.WriteString(n)
		in.WriteByte('\n')
	}
	cmd.Stdin = &in
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	blobs, ids := map[string][]byte{}, map[string]string{}
	br := bufio.NewReaderSize(stdout, 64<<10)
	var rerr error
	for _, n := range names {
		header, err := br.ReadString('\n')
		if err != nil {
			rerr = err
			break
		}
		f := strings.Fields(header)
		if len(f) == 2 && f[1] == "missing" || len(f) >= 2 && f[1] == "ambiguous" {
			continue
		}
		if len(f) != 3 {
			rerr = errfmt.Errorf("git cat-file: unexpected header %q", header)
			break
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			rerr = errfmt.Errorf("git cat-file: unexpected header %q", header)
			break
		}
		body := make([]byte, size+1)
		if _, err := io.ReadFull(br, body); err != nil {
			rerr = err
			break
		}
		if f[1] != "blob" {
			continue
		}
		blobs[f[0]] = body[:size]
		blobs[n] = body[:size]
		ids[n] = f[0]
	}
	if rerr != nil {
		cancel()
	}
	werr := cmd.Wait()
	if rerr != nil {
		return nil, nil, errfmt.Errorf("git cat-file: %w", rerr)
	}
	if werr != nil {
		return nil, nil, errfmt.Errorf("git cat-file: %s", strings.TrimSpace(stderr.String()+" "+werr.Error()))
	}
	return blobs, ids, nil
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
	cmd := repoGit(ctx, top, "check-attr", "-z", "--stdin", "diff", "filter", "text", "eol")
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
		case "filter":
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

func pairRenames(changes []change, sides []side) {
	var gone, fresh []int
	for i, c := range changes {
		s := &sides[i]
		switch {
		case s.drop || s.cached != nil || s.binary:
		case !s.newOK && s.oldOK && c.oldPath == "":
			gone = append(gone, i)
		case c.untracked && s.newOK:
			fresh = append(fresh, i)
		}
	}
	if len(gone) == 0 || len(fresh) == 0 || len(gone) > renamePairsMax || len(fresh) > renamePairsMax {
		return
	}
	used := map[int]bool{}
	for _, g := range gone {
		best, bestScore := -1, 0.5
		for _, f := range fresh {
			if used[f] {
				continue
			}
			if score := similarity(sides[g].old, sides[f].new); score >= bestScore {
				best, bestScore = f, score
			}
		}
		if best < 0 {
			continue
		}
		used[best] = true
		c := &changes[best]
		c.oldPath, c.oldOID, c.oldMode, c.untracked = changes[g].path, changes[g].oldOID, changes[g].oldMode, false
		sides[best].old, sides[best].oldOK = sides[g].old, true
		sides[g].drop = true
	}
}

func similarity(a, b []byte) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if bytes.Equal(a, b) {
		return 1
	}
	la, _, _ := textLines(a)
	lb, _, _ := textLines(b)
	if min(len(la), len(lb))*2 < max(len(la), len(lb)) {
		return 0
	}
	count := make(map[string]int, len(la))
	for _, l := range la {
		count[l]++
	}
	common := 0
	for _, l := range lb {
		if count[l] > 0 {
			count[l]--
			common++
		}
	}
	return float64(2*common) / float64(len(la)+len(lb))
}

func (e *Engine) fileDiff(c change, s *side, ctxLines, maxLines int, paged bool) (File, int, int) {
	if s.cached != nil {
		return cloneFile(s.cached.file), s.cached.lines, s.cached.textLen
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
		return File{}, 0, 0
	}
	lines, textLen := 0, 0
	var sc *script
	if s.binary {
		f.Binary = true
		f.Hunks = nil
	} else {
		sc = newScript(s.old, s.new, ctxLines)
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
	if s.newOK || sc != nil {
		size := 256 + len(c.path) + textLen + 96*len(f.Hunks)
		if sc == nil {
			size += 96 * lines
		} else {
			size += sc.bytes
		}
		e.mu.Lock()
		cf := &cachedFile{key: cacheKey(c, ctxLines, maxLines, paged), fp: s.fp, readAt: s.readAt, file: cloneFile(f), lines: lines, textLen: textLen, script: sc}
		e.cache.put("f"+c.path, lruItem{size: size, file: cf})
		e.mu.Unlock()
	}
	return f, lines, textLen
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

func newScript(old, new []byte, ctxLines int) *script {
	a, ka, aNoNL := textLines(old)
	b, kb, bNoNL := textLines(new)
	ra, rb := linediff.Changes(ka, kb)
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
	return s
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

func diffText(old, new []byte, ctxLines, maxLines int) (added, removed int, hunks []Hunk, lines int) {
	s := newScript(old, new, ctxLines)
	if maxLines > 0 && s.lines > maxLines {
		return s.added, s.removed, nil, s.lines
	}
	return s.added, s.removed, s.hunks(true), s.lines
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
	names := make([]string, 0, len(paths))
	e.mu.Lock()
	olds := make([][]byte, len(paths))
	have := make([]bool, len(paths))
	for i, p := range paths {
		name := from + ":" + p
		if id, ok := e.names[name]; ok {
			if id == "" {
				have[i] = true
				continue
			}
			if b, ok := e.blob(id); ok {
				olds[i], have[i] = b, true
				continue
			}
		}
		names = append(names, name)
	}
	e.mu.Unlock()
	if len(names) > 0 {
		blobs, ids, err := catBatch(ctx, top, names)
		if err != nil {
			return "", err
		}
		e.mu.Lock()
		if len(e.names) > engineNameMax {
			clear(e.names)
		}
		for i, p := range paths {
			if have[i] {
				continue
			}
			name := from + ":" + p
			id := ids[name]
			e.names[name] = id
			if id != "" {
				e.putBlob(id, blobs[name])
				olds[i] = blobs[name]
			}
			have[i] = true
		}
		e.mu.Unlock()
	}
	var out strings.Builder
	for i, p := range paths {
		old := olds[i]
		full := filepath.Join(top, filepath.FromSlash(p))
		fp, newOK := stat(full)
		var nb []byte
		if newOK {
			b, err := readSide(full, fp.mode)
			if err != nil {
				newOK = false
			} else {
				nb = b
			}
		}
		oldOK := old != nil || e.knownEmpty(from+":"+p)
		if !oldOK && !newOK || oldOK && newOK && bytes.Equal(old, nb) || isBinary(old) || isBinary(nb) {
			continue
		}
		fmt.Fprintf(&out, "diff --git a/%s b/%s\n", p, p)
		if oldOK {
			fmt.Fprintf(&out, "--- a/%s\n", p)
		} else {
			out.WriteString("--- /dev/null\n")
		}
		if newOK {
			fmt.Fprintf(&out, "+++ b/%s\n", p)
		} else {
			out.WriteString("+++ /dev/null\n")
		}
		_, _, hunks, _ := diffText(old, nb, 0, 0)
		for _, h := range hunks {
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
