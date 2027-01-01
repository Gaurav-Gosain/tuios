package session

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type fileEnd struct {
	source    string
	copyRoot  string
	confirmed string
	human     bool
	d         *Daemon
	host      string
	wire      *atomic.Int64
	ack       func(int64)
	gate      *connState
	acc       access
	hold      string
}

func callError(verr *verbError) error {
	return &VerbCallError{Code: verr.Code, Message: verr.Message}
}

func (e fileEnd) readable(path string) error {
	if e.acc == (access{}) {
		return nil
	}
	if verr := e.d.accCheckRead(e.acc, path); verr != nil {
		return callError(verr)
	}
	return nil
}

func (e fileEnd) copyFS(path, id string) (fileFS, error) {
	f, verr := e.d.copyFS(e.acc, nil, path, id)
	if verr != nil {
		return fileFS{}, callError(verr)
	}
	return f, nil
}

func (e fileEnd) writeFS(paths ...string) (fileFS, error) {
	if e.acc == (access{}) {
		return fileFS{}, nil
	}
	fsys, verr := e.d.accWriteFS(e.acc, paths...)
	if verr != nil {
		return fileFS{}, callError(verr)
	}
	return fsys, nil
}

type statResult struct {
	resolved  string
	links     bool
	link      []byte
	protected string
	receive   bool
	exists    bool
	isDir     bool
	size      int64
	perm      uint32
	mtime     int64
}

func (e fileEnd) local() bool { return e.host == "" }

func (e fileEnd) name() string {
	if e.local() {
		return "this machine"
	}
	return e.host
}

func (e fileEnd) stat(ctx context.Context, path string) (statResult, error) {
	if e.local() {
		p, verr := expandPath(path)
		if verr != nil {
			return statResult{}, &VerbCallError{Code: verr.Code, Message: verr.Message}
		}
		if err := e.readable(p); err != nil {
			return statResult{}, err
		}
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return statResult{}, nil
		}
		if err != nil {
			return statResult{}, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			return statResult{links: true, exists: true, link: []byte(target)}, err
		}
		return statResult{links: true, exists: true, isDir: fi.IsDir(), size: fi.Size(), perm: uint32(fi.Mode().Perm()), mtime: fi.ModTime().UnixMilli()}, nil
	}
	var r struct {
		Resolved  string   `json:"resolved"`
		Links     bool     `json:"links"`
		Link      []byte   `json:"link"`
		Protected string   `json:"protected"`
		Receive   bool     `json:"receive"`
		Exists    bool     `json:"exists"`
		Size      int64    `json:"size"`
		Info      FileInfo `json:"info"`
	}
	if err := e.call(ctx, "file-stat", map[string]any{"path": path}, &r); err != nil {
		return statResult{}, err
	}
	if r.Info.Kind == "symlink" && len(r.Link) == 0 {
		r.Link = []byte(r.Info.Link)
	}
	return statResult{resolved: r.Resolved, links: r.Links, link: r.Link, protected: r.Protected, receive: r.Receive, exists: r.Exists, isDir: r.Info.Kind == "dir" || !r.Links && r.Info.isDirLike(), size: r.Size, perm: r.Info.Perm, mtime: r.Info.MTime}, nil
}

const (
	relApart  = "apart"
	relSame   = "same"
	relInside = "inside"
)

func pathRelation(src, target string) (string, error) {
	si, err := os.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return relApart, nil
	}
	if err != nil {
		return "", err
	}
	for p := target; ; {
		if ti, err := os.Stat(p); err == nil && os.SameFile(si, ti) {
			if p == target {
				return relSame, nil
			}
			return relInside, nil
		}
		parent := filepath.Dir(p)
		if !si.IsDir() || parent == p {
			return relApart, nil
		}
		p = parent
	}
}

func (e fileEnd) relation(ctx context.Context, src, target string) (rel string, known bool, err error) {
	if e.local() {
		s, verr := expandPath(src)
		if verr != nil {
			return "", false, callError(verr)
		}
		t, verr := expandPath(target)
		if verr != nil {
			return "", false, callError(verr)
		}
		if err := e.readable(s); err != nil {
			return "", false, err
		}
		if err := e.readable(t); err != nil {
			return "", false, err
		}
		rel, err := pathRelation(s, t)
		return rel, err == nil, err
	}
	var r struct {
		Relation string `json:"relation"`
	}
	if err := e.call(ctx, "file-stat", map[string]any{"path": target, "relation_to": src}, &r); err != nil {
		return "", false, err
	}
	return r.Relation, r.Relation != "", nil
}

func (e fileEnd) partSize(ctx context.Context, path, id string) (int64, error) {
	if e.local() {
		fsys, err := e.copyFS(path, id)
		if err != nil {
			return 0, err
		}
		defer fsys.Close()
		fi, err := fsys.Lstat(fsys.partName(path, id))
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		return fi.Size(), nil
	}
	var r struct {
		Size int64 `json:"size"`
	}
	err := e.call(ctx, "file-stat", map[string]any{"path": path, "part": true, "part_id": id}, &r)
	return r.Size, err
}

func (e fileEnd) hash(ctx context.Context, path string, off, length int64) (string, error) {
	if e.local() {
		f, _, verr, err := e.d.accOpenRead(e.acc, path)
		if verr != nil {
			return "", callError(verr)
		}
		if err != nil {
			return "", err
		}
		defer func() { _ = f.Close() }()
		sum, _, err := hashOpen(ctx, f, off, length)
		return sum, err
	}
	params := map[string]any{"path": path, "offset": off}
	if e.copyRoot != "" {
		params["copy_root"] = e.copyRoot
	}
	if length >= 0 {
		params["length"] = length
	}
	var r struct {
		SHA256 string `json:"sha256"`
	}
	err := e.callTimeout(ctx, "file-hash", params, &r, transferHashTimeout)
	return r.SHA256, err
}

func (e fileEnd) partHash(ctx context.Context, path, id string, off, length int64) (string, error) {
	if e.local() {
		fsys, err := e.copyFS(path, id)
		if err != nil {
			return "", err
		}
		defer fsys.Close()
		sum, _, err := hashRangeIn(ctx, fsys, fsys.partName(path, id), off, length)
		return sum, err
	}
	params := map[string]any{"path": path, "offset": off, "part": true, "part_id": id, "length": length}
	var r struct {
		SHA256 string `json:"sha256"`
	}
	err := e.callTimeout(ctx, "file-hash", params, &r, transferHashTimeout)
	return r.SHA256, err
}

type readStream struct {
	r           io.Reader
	size, mtime int64
	compressed  bool
	trailer     func() (string, error)
	close       func() error
}

func (s *readStream) Read(p []byte) (int, error) { return s.r.Read(p) }
func (s *readStream) Close() error               { return s.close() }

func (e fileEnd) openRead(ctx context.Context, path string, off int64, compress bool) (*readStream, error) {
	if e.local() {
		f, fi, verr, err := e.d.accOpenRead(e.acc, path)
		if verr != nil {
			return nil, callError(verr)
		}
		if err != nil {
			return nil, err
		}
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
		return &readStream{r: f, size: fi.Size(), mtime: fi.ModTime().UnixMilli(), trailer: func() (string, error) { return "", nil }, close: f.Close}, nil
	}
	c, err := e.dial(ctx, true)
	if err != nil {
		return nil, err
	}
	c.count(e.wire)
	params := map[string]any{"path": path, "mode": "read", "offset": off, "sum": off == 0}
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
		Sum        bool  `json:"sum"`
	}
	if err := jsonx.Unmarshal(raw, &r); err != nil {
		_ = c.Close()
		return nil, err
	}
	s := &readStream{r: c.br, size: r.Size, mtime: r.MTime, compressed: r.Compressed, close: c.Close}
	var fr io.ReadCloser
	if r.Compressed {
		fr = getFlateReader(c.br)
		s.r = fr
	}
	s.trailer = func() (string, error) {
		if fr != nil {
			if err := flateEnd(fr); err != nil {
				return "", err
			}
			putFlateReader(fr)
			fr = nil
		}
		if !r.Sum {
			return "", nil
		}
		line, err := readBoundedLine(c.br, 4<<10)
		if err != nil {
			return "", err
		}
		var t struct {
			SHA256 string `json:"sha256"`
			Error  string `json:"error"`
		}
		if err := jsonx.Unmarshal(line, &t); err != nil {
			return "", err
		}
		if t.Error != "" {
			return "", permanent(ErrVerbSourceChanged, t.Error)
		}
		return t.SHA256, nil
	}
	return s, nil
}

func (e fileEnd) openWrite(ctx context.Context, path, id string, off, length int64, compress bool) (io.WriteCloser, func() error, error) {
	if e.local() {
		fsys, err := e.copyFS(path, id)
		if err != nil {
			return nil, nil, err
		}
		defer fsys.Close()
		dir := filepath.Dir(path)
		if verr := e.d.openCopyFolder(e.gate, fsys, dir, e.hold); verr != nil {
			return nil, nil, callError(verr)
		}
		if verr := e.d.heldAgainst(path, e.hold); verr != nil {
			return nil, nil, callError(verr)
		}
		part := fsys.partName(path, id)
		release, verr := e.d.claimLinkWrite(e.gate, fsys.confine(path), part, off, length)
		if verr != nil {
			return nil, nil, callError(verr)
		}
		f, err := openPart(fsys, part)
		if err != nil {
			release()
			return nil, nil, err
		}
		w := &partWriter{File: f, release: release, ack: e.ack}
		e.d.transfers.parts.note(filepath.Dir(part))
		if err := f.Truncate(off); err != nil {
			_ = w.Close()
			return nil, nil, err
		}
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
	c, err := e.dial(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	c.count(e.wire)
	params := map[string]any{"path": path, "mode": "write", "offset": off, "length": length, "part_id": id, "progress": true}
	if e.hold != "" {
		params["hold"] = e.hold
	}
	if compress {
		params["compress"] = true
	}
	if e.confirmed != "" {
		params["confirmed"] = e.confirmed
	}
	if _, err := c.call(ctx, "open-file-stream", params, 30*time.Second); err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	return c, e.writeReplies(ctx, c, e.ack, off+length), nil
}

func (e fileEnd) writeReplies(ctx context.Context, c *hostFiles, ack func(int64), want int64) func() error {
	type res struct {
		line []byte
		err  error
	}
	got := make(chan res, 1)
	go func() {
		line, err := readWriteReplies(c.br, ack)
		got <- res{line, err}
	}()
	return func() error {
		defer func() { _ = c.Close() }()
		var r res
		select {
		case r = <-got:
		case <-time.After(2 * time.Minute):
			return errors.New("the far side did not confirm the write")
		case <-ctx.Done():
			return ctx.Err()
		}
		if r.err != nil {
			return r.err
		}
		return writeReplyError(r.line, e.host, want)
	}
}

func readWriteReplies(br *bufio.Reader, ack func(int64)) ([]byte, error) {
	var told int64
	for {
		line, err := readBoundedLine(br, 64<<10)
		if err != nil {
			return nil, err
		}
		var r struct {
			PartSize *int64 `json:"part_size"`
			Written  int64  `json:"written"`
			Error    string `json:"error"`
		}
		if jsonx.Unmarshal(line, &r) != nil || r.PartSize != nil || r.Error != "" {
			if ack != nil && r.Error == "" && r.Written > told {
				ack(r.Written - told)
			}
			return line, nil
		}
		if ack != nil && r.Written > told {
			ack(r.Written - told)
			told = r.Written
		}
	}
}

type partWriter struct {
	*os.File
	release func()
	ack     func(int64)
}

func (w *partWriter) Write(b []byte) (int, error) {
	n, err := w.File.Write(b)
	if w.ack != nil {
		w.ack(int64(n))
	}
	return n, err
}

func (w *partWriter) Close() error {
	err := w.File.Close()
	w.release()
	return err
}

func writeReplyError(line []byte, host string, want int64) error {
	var out struct {
		PartSize int64  `json:"part_size"`
		Error    string `json:"error"`
		Code     string `json:"code"`
	}
	if err := jsonx.Unmarshal(line, &out); err != nil {
		return err
	}
	if out.Error != "" {
		if out.Code != "" {
			return &VerbCallError{Code: out.Code, Message: out.Error}
		}
		return errors.New(out.Error)
	}
	if out.PartSize != want {
		return errfmt.Errorf("the part on %s holds %d bytes, want %d", host, out.PartSize, want)
	}
	return nil
}

func (e fileEnd) commit(ctx context.Context, path, id, sum, conflict string, perm uint32, mtime int64, label, known string) (string, bool, error) {
	if e.local() {
		fsys, err := e.copyFS(path, id)
		if err != nil {
			return "", false, err
		}
		defer fsys.Close()
		if known == "" {
			known = e.d.transfers.sums.take(fsys, fsys.partName(path, id))
		}
		final, _, skipped, verr := commitPart(ctx, fsys, fsys.confine(path), id, sum, conflict, perm, mtime, commitOpts{known: known, label: label, held: e.d.heldCheck(path, e.hold)})
		if e.gate != nil {
			e.d.linkFiles.partDone(e.gate, fsys.partName(path, id))
		}
		if verr != nil {
			return "", false, &VerbCallError{Code: verr.Code, Message: verr.Message}
		}
		return final, skipped, nil
	}
	var r struct {
		Path    string `json:"path"`
		Skipped bool   `json:"skipped"`
	}
	params := map[string]any{"path": path, "sha256": sum, "conflict": conflict, "part_id": id}
	if perm != 0 {
		params["perm"] = perm
	}
	if mtime > 0 {
		params["mtime"] = mtime
	}
	if label != "" && conflict == "keep-both" {
		params["label"] = label
	}
	if e.hold != "" {
		params["hold"] = e.hold
	}
	if e.confirmed != "" {
		params["confirmed"] = e.confirmed
	}
	err := e.callTimeout(ctx, "file-commit", params, &r, transferHashTimeout)
	return r.Path, r.Skipped, err
}

func (e fileEnd) abort(ctx context.Context, path, id string) error {
	if e.local() {
		fsys, err := e.copyFS(path, id)
		if err != nil {
			return err
		}
		defer fsys.Close()
		err = fsys.discardPart(fsys.partName(path, id))
		if e.gate != nil {
			e.d.linkFiles.partDone(e.gate, fsys.partName(path, id))
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return e.call(ctx, "file-abort", map[string]any{"path": path, "part_id": id}, nil)
}

func (e fileEnd) mkdir(ctx context.Context, path string) error {
	if e.local() {
		if e.readable(path) == nil {
			if fi, err := os.Stat(path); err == nil && fi.IsDir() {
				return nil
			}
		}
		fsys, v := e.d.copyWriteFS(e.acc, nil, path)
		if v != nil {
			return callError(v)
		}
		defer fsys.Close()
		if verr := e.d.prepareCopyDir(e.gate, fsys, path, e.hold); verr != nil {
			return callError(verr)
		}
		return fsys.MkdirAll(fsys.confineDir(path), 0o755)
	}
	params := map[string]any{"path": path}
	if e.hold != "" {
		params["hold"] = e.hold
	}
	return e.call(ctx, "file-mkdir", params, nil)
}

func (e fileEnd) remove(ctx context.Context, path string, recursive bool) error {
	if e.local() {
		fsys, err := e.writeFS(path)
		if err != nil {
			return err
		}
		defer fsys.Close()
		if verr := e.d.heldAgainst(path, e.hold); verr != nil {
			return callError(verr)
		}
		if recursive {
			return fsys.RemoveAll(fsys.confine(path))
		}
		return fsys.Remove(fsys.confine(path))
	}
	params := map[string]any{"path": path, "recursive": recursive}
	if e.hold != "" {
		params["hold"] = e.hold
	}
	return e.call(ctx, "file-remove", params, nil)
}

const removeBatch = 256

func (e fileEnd) removeEach(ctx context.Context, paths []string, answer func(error) error) error {
	if e.local() {
		for _, p := range paths {
			if err := answer(e.remove(ctx, p, false)); err != nil {
				return err
			}
		}
		return nil
	}
	var c *hostFiles
	defer func() {
		if c != nil {
			_ = c.Close()
		}
	}()
	for len(paths) > 0 {
		batch := paths[:min(len(paths), removeBatch)]
		done := 0
		var stop, err error
		if c == nil {
			c, err = e.d.dialHostFiles(ctx, e.host, false)
		}
		if err == nil {
			params := make([]map[string]any, len(batch))
			for i, p := range batch {
				params[i] = map[string]any{"path": p, "recursive": false}
				if e.hold != "" {
					params[i]["hold"] = e.hold
				}
			}
			done, err = c.callEach(ctx, "file-remove", params, 30*time.Second, func(err error) error {
				stop = answer(err)
				return stop
			})
		}
		if stop != nil {
			return stop
		}
		if err != nil {
			if c != nil {
				_ = c.Close()
				c = nil
			}
			if stop := answer(err); stop != nil {
				return stop
			}
			done++
		}
		paths = paths[done:]
	}
	return nil
}

func (e fileEnd) holdOn(ctx context.Context, path string) (pathHold, error) {
	if e.local() {
		return e.d.holdOn(path, e.hold), nil
	}
	var r struct {
		Hold pathHold `json:"hold"`
	}
	err := e.call(ctx, "file-stat", map[string]any{"path": path, "hold": e.hold}, &r)
	return r.Hold, err
}

func (e fileEnd) walk(ctx context.Context, path string, links bool) (walkResult, error) {
	if e.local() {
		root, verr := e.d.accWalkRoot(e.acc, path)
		if verr != nil {
			return walkResult{}, callError(verr)
		}
		w, err := walkTree(root, fileWalkMax, links, e.d.linkWalkDenied(e.acc.cs))
		if isWalkTooLarge(err) {
			return walkResult{}, permanent(ErrVerbInvalidParams, err.Error())
		}
		return w, err
	}
	c, err := e.dial(ctx, true)
	if err != nil {
		return walkResult{}, err
	}
	defer func() { _ = c.Close() }()
	c.count(e.wire)
	params := map[string]any{"path": path, "stream": true}
	if links {
		params["links"] = true
	}
	raw, err := c.call(ctx, "file-walk", params, 2*time.Minute)
	if err != nil {
		return walkResult{}, err
	}
	var reply struct {
		Stream       bool          `json:"stream"`
		Entries      []WalkEntry   `json:"entries"`
		Bytes        int64         `json:"bytes"`
		Skipped      []SkippedItem `json:"skipped"`
		SkippedCount int           `json:"skipped_count"`
		Denied       int           `json:"denied"`
	}
	if err := jsonx.Unmarshal(raw, &reply); err != nil {
		return walkResult{}, err
	}
	if !reply.Stream {
		if len(reply.Skipped) > fileWalkSkippedMax {
			reply.Skipped = reply.Skipped[:fileWalkSkippedMax]
		}
		return walkResult{entries: reply.Entries, total: reply.Bytes, skipped: reply.Skipped, skippedCount: max(reply.SkippedCount, len(reply.Skipped)), denied: max(reply.Denied, 0)}, nil
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	var out walkResult
	for {
		line, err := readBoundedLine(c.br, 64<<10)
		if err != nil {
			if ctx.Err() != nil {
				return walkResult{}, ctx.Err()
			}
			return walkResult{}, err
		}
		var rec struct {
			WalkEntry
			End          bool          `json:"end"`
			Bytes        int64         `json:"bytes"`
			Skipped      []SkippedItem `json:"skipped"`
			SkippedCount int           `json:"skipped_count"`
			Denied       int           `json:"denied"`
			Code         string        `json:"code"`
			Error        string        `json:"error"`
		}
		if err := jsonx.Unmarshal(line, &rec); err != nil {
			return walkResult{}, errfmt.Errorf("the walk of %s did not decode: %w", path, err)
		}
		if rec.End {
			if rec.Code != "" {
				return walkResult{}, &VerbCallError{Code: rec.Code, Message: rec.Error}
			}
			if len(rec.Skipped) > fileWalkSkippedMax {
				rec.Skipped = rec.Skipped[:fileWalkSkippedMax]
			}
			out.skipped, out.skippedCount = rec.Skipped, max(rec.SkippedCount, len(rec.Skipped))
			out.denied = max(rec.Denied, 0)
			return out, nil
		}
		if len(out.entries) >= fileWalkMax {
			return walkResult{}, permanent(ErrVerbInvalidParams, errWalkTooLarge(fileWalkMax).Error())
		}
		if rec.Size < 0 {
			return walkResult{}, permanent(ErrVerbInvalidParams, "the walk of "+path+" names a file with a size below zero")
		}
		out.entries = append(out.entries, rec.WalkEntry)
		out.total += rec.Size
	}
}

func (e fileEnd) receiveDir(ctx context.Context) (string, error) {
	if e.local() {
		dir, verr := e.d.receiveFolder(e.gate)
		if verr != nil {
			return "", callError(verr)
		}
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir, nil
		}
		return dir, e.mkdir(ctx, dir)
	}
	var r struct {
		Path string `json:"path"`
	}
	params := map[string]any{"path": "~", "receive": true}
	if e.hold != "" {
		params["hold"] = e.hold
	}
	err := e.call(ctx, "file-mkdir", params, &r)
	if ve, ok := errors.AsType[*VerbCallError](err); ok && ve.Code == ErrVerbInvalidParams && ve.Message == "verb file-mkdir has no parameter receive" {
		delete(params, "receive")
		err = e.call(ctx, "file-mkdir", params, &r)
	}
	if err != nil {
		return "", err
	}
	if r.Path == "" {
		return "", errfmt.Errorf("%s did not name its receive folder", e.host)
	}
	return r.Path, nil
}

const (
	fileCheckBatch     = 2000
	fileCheckHashBytes = 512 << 20
)

func (e fileEnd) check(ctx context.Context, root string, rels []string, hash bool) ([]FileCheck, error) {
	if e.local() {
		return e.d.checkFiles(ctx, e.acc, root, rels, hash)
	}
	out := make([]FileCheck, 0, len(rels))
	for len(rels) > 0 {
		n := min(len(rels), fileCheckBatch)
		var r struct {
			Entries []FileCheck `json:"entries"`
		}
		if err := e.callTimeout(ctx, "file-check", map[string]any{"root": root, "rels": rels[:n], "hash": hash}, &r, transferHashTimeout); err != nil {
			return nil, err
		}
		if len(r.Entries) != n {
			return nil, errfmt.Errorf("file-check on %s answered %d entries for %d files", e.host, len(r.Entries), n)
		}
		out = append(out, r.Entries...)
		rels = rels[n:]
	}
	return out, nil
}

func (e fileEnd) freeName(ctx context.Context, path string) (string, error) {
	if e.local() {
		fsys, err := e.writeFS(path)
		if err != nil {
			return "", err
		}
		defer fsys.Close()
		return freeNameIn(fsys, fsys.confine(path), ""), nil
	}
	dir, base := filepath.Split(path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 2; i < 1000; i++ {
		cand := dir + fmt.Sprintf("%s %d%s", stem, i, ext)
		st, err := e.stat(ctx, cand)
		if err != nil {
			return "", err
		}
		if !st.exists {
			return cand, nil
		}
	}
	return "", permanent(ErrVerbFileExists, "no free name for "+path)
}

//go:noinline
func (e fileEnd) call(ctx context.Context, verb string, params any, out any) error {
	return e.callTimeout(ctx, verb, params, out, 30*time.Second)
}

func (e fileEnd) callTimeout(ctx context.Context, verb string, params any, out any, timeout time.Duration) error {
	c, err := e.dial(ctx, false)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	raw, err := c.call(ctx, verb, params, timeout)
	if err != nil {
		return err
	}
	if out != nil {
		return jsonx.Unmarshal(raw, out)
	}
	return nil
}

type hostFiles struct {
	rw   io.ReadWriteCloser
	br   *bufio.Reader
	id   int
	wire *atomic.Int64
}

func (c *hostFiles) Write(p []byte) (int, error) {
	n, err := c.rw.Write(p)
	if c.wire != nil {
		c.wire.Add(int64(n))
	}
	return n, err
}
func (c *hostFiles) Close() error { return c.rw.Close() }

func (c *hostFiles) count(wire *atomic.Int64) {
	if wire == nil {
		return
	}
	c.wire = wire
	c.br.Reset(&countingReader{r: c.rw, n: wire})
}

type countingReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

func (d *Daemon) dialHostFiles(ctx context.Context, host string, bulk bool) (*hostFiles, error) {
	return (fileEnd{d: d, host: host}).dial(ctx, bulk)
}

func (e fileEnd) dial(ctx context.Context, bulk bool) (*hostFiles, error) {
	d, host := e.d, e.host
	if d.dialFiles != nil {
		octx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return d.dialFiles(octx, host, bulk)
	}
	if d.federation == nil {
		return nil, &VerbCallError{Code: ErrVerbUnknownHost, Message: "no hosts are configured"}
	}
	octx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	rw, err := d.federation.OpenConnectionAs(octx, host, federation.StreamOpen{Bulk: bulk, Human: e.human})
	if err != nil {
		msg, code := federationErrorText(err)
		return nil, &VerbCallError{Code: code, Message: msg}
	}
	return &hostFiles{rw: rw, br: bufio.NewReaderSize(rw, 256<<10)}, nil
}

func (e fileEnd) dialLane(ctx context.Context, lane int) (*hostFiles, error) {
	d, host := e.d, e.host
	if lane == 0 || d.federation == nil {
		return e.dial(ctx, true)
	}
	octx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	rw, err := d.federation.OpenBulkAs(octx, host, lane, e.human)
	if err != nil {
		msg, code := federationErrorText(err)
		return nil, &VerbCallError{Code: code, Message: msg}
	}
	return &hostFiles{rw: rw, br: bufio.NewReaderSize(rw, 256<<10)}, nil
}

const (
	answerAfterCut   = 5 * time.Second
	writeAfterAnswer = time.Second
)

func (c *hostFiles) call(ctx context.Context, verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	raw, err := c.callOnce(ctx, verb, params, timeout)
	if ve, ok := errors.AsType[*VerbCallError](err); ok && ve.Code == ErrVerbInvalidParams && ve.Message == "verb "+verb+" has no parameter hold" {
		if m, ok := params.(map[string]any); ok && m["hold"] == "" {
			m = maps.Clone(m)
			delete(m, "hold")
			return c.callOnce(ctx, verb, m, timeout)
		}
	}
	return raw, err
}

func (c *hostFiles) callOnce(ctx context.Context, verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	c.id++
	req := map[string]any{"id": c.id, "verb": verb, "params": params}
	line, err := jsonx.Marshal(req)
	if err != nil {
		return nil, err
	}
	type res struct {
		line []byte
		err  error
	}
	got, wrote := make(chan res, 1), make(chan error, 1)
	go func() {
		_, err := c.Write(append(line, '\n'))
		wrote <- err
	}()
	go func() {
		l, err := readBoundedLine(c.br, 16<<20)
		got <- res{l, err}
	}()
	var r res
	var writeErr error
	var late <-chan time.Time
	t := time.NewTimer(timeout)
	defer t.Stop()
	for answered := false; !answered; {
		select {
		case r = <-got:
			answered = true
		case writeErr = <-wrote:
			wrote = nil
			if writeErr != nil {
				late = time.After(answerAfterCut)
			}
		case <-late:
			_ = c.rw.Close()
			return nil, writeErr
		case <-t.C:
			_ = c.rw.Close()
			return nil, errfmt.Errorf("%s did not answer in %v", verb, timeout)
		case <-ctx.Done():
			_ = c.rw.Close()
			return nil, ctx.Err()
		}
	}
	if r.err != nil {
		return nil, cmp.Or(writeErr, r.err)
	}
	if wrote != nil {
		select {
		case <-wrote:
		case <-time.After(writeAfterAnswer):
			_ = c.rw.Close()
		}
	}
	return hostAnswer(verb, r.line)
}

func hostAnswer(verb string, line []byte) (json.RawMessage, error) {
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string    `json:"code"`
			Message string    `json:"message"`
			Hint    *VerbHint `json:"hint"`
		} `json:"error"`
	}
	if err := jsonx.Unmarshal(line, &resp); err != nil {
		return nil, errfmt.Errorf("the answer to %s did not decode: %w", verb, err)
	}
	if resp.Error != nil {
		return nil, &VerbCallError{Code: resp.Error.Code, Message: resp.Error.Message, Hint: resp.Error.Hint}
	}
	return resp.Result, nil
}

func (c *hostFiles) callEach(ctx context.Context, verb string, params []map[string]any, timeout time.Duration, answer func(error) error) (int, error) {
	var lines []byte
	for _, p := range params {
		c.id++
		line, err := jsonx.Marshal(map[string]any{"id": c.id, "verb": verb, "params": p})
		if err != nil {
			return 0, err
		}
		lines = append(append(lines, line...), '\n')
	}
	defer context.AfterFunc(ctx, func() { _ = c.rw.Close() })()
	late := time.AfterFunc(timeout, func() { _ = c.rw.Close() })
	defer late.Stop()
	go func() { _, _ = c.Write(lines) }()
	for i := range params {
		line, err := readBoundedLine(c.br, 16<<20)
		if err != nil {
			if !late.Stop() {
				err = errfmt.Errorf("%s did not answer in %v", verb, timeout)
			}
			return i, cmp.Or(ctx.Err(), err)
		}
		late.Reset(timeout)
		_, err = hostAnswer(verb, line)
		if err := answer(err); err != nil {
			return i + 1, err
		}
	}
	return len(params), nil
}

func readBoundedLine(br *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := br.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > limit {
			return nil, errors.New("the answer is larger than the limit")
		}
		if err == nil {
			return buf, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return nil, err
	}
}
