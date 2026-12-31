package session

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/pidwait"
)

const (
	waitPid     = "pid"
	waitFile    = "file"
	waitChanged = "file-changed"
)

const (
	waitFileMaxPattern = 1024
	waitFileMaxLine    = 64 << 10
	waitFileChunk      = 256 << 10
	waitFileShownLine  = 200
)

// WaitPIDStamp identifies a process across local daemon reconnects.
func WaitPIDStamp(pid int) string {
	if start, ok := processStartTime(pid); ok {
		return strconv.FormatUint(start, 10)
	}
	return ""
}

func (d *Daemon) waitPidExit(ctx context.Context, pid int, after string) (any, *verbError) {
	err := pidwait.Wait(ctx, pid, func() bool { return after == "" || WaitPIDStamp(pid) == after })
	switch {
	case err == nil:
		return waitMatched(waitPid, map[string]any{"pid": pid, "was_running": true}), nil
	case errors.Is(err, pidwait.ErrNotRunning):
		return waitMatched(waitPid, map[string]any{"pid": pid, "was_running": after != ""}), nil
	}
	if ctx.Err() != nil {
		return nil, hintedVerbError(ErrVerbTimeout, "timed out waiting for process "+strconv.Itoa(pid)+" to exit", &VerbHint{
			Param:  "timeout",
			Detail: "The process still runs. Raise timeout (milliseconds).",
		})
	}
	return nil, newVerbError(ErrVerbInternal, "cannot wait for process "+strconv.Itoa(pid)+": "+err.Error())
}

func (d *Daemon) fileWaitRefusal(cs *connState, path string) *verbError {
	if cs == nil {
		return nil
	}
	if cs.viaLink {
		if !d.linkPolicy(cs).Allows(config.LinkAllowFiles) {
			return hintedVerbError(ErrVerbForbidden, "wait-for file reads a file, and the link's policy on this machine does not allow files", &VerbHint{
				Detail:  "Nothing was read. Add \"files\" to allow in the [hosts] table for this machine.",
				Missing: []string{"files"},
			})
		}
		return d.checkLinkRead(cs, path)
	}
	if cs.scope.Load() != nil {
		return newVerbError(ErrVerbForbidden, "wait-for file reads a file, and a restricted connection may not. Nothing was read")
	}
	if ta := cs.tokenBound.Load(); ta != nil && !ta.grants.Has(GrantAdmin) {
		return newVerbError(ErrVerbForbidden, "wait-for file reads a file, and an agent token without the admin grant may not. Nothing was read")
	}
	pa := d.paneAuthority(cs)
	if pa == nil || pa.grants.Has(GrantAdmin) {
		return nil
	}
	if !pa.grants.Has(GrantFiles) {
		return d.grantForbidden("wait-for", pa, "wait-for file reads a file, which needs the files grant")
	}
	root := d.paneFolder(pa)
	if root == "" {
		return d.grantForbidden("wait-for", pa, noFolderReason)
	}
	if !pathUnder(realPath(path), root) {
		return d.grantForbidden("wait-for", pa, echoName(path)+" is outside the pane's folder "+echoName(root)+", and the files grant reaches only that")
	}
	return nil
}

func (d *Daemon) fileWaitRoot(cs *connState) string {
	if cs == nil || cs.viaLink {
		return ""
	}
	pa := d.paneAuthority(cs)
	if pa == nil || pa.grants.Has(GrantAdmin) {
		return ""
	}
	return d.paneFolder(pa)
}

// WaitFileStamp lets a local client keep the original baseline across reconnects.
func WaitFileStamp(info os.FileInfo) string {
	if info == nil {
		return "missing"
	}
	id := fileIDOf(info)
	return waitFileStamp(info, id.dev, id.ino)
}

func waitFileStamp(info os.FileInfo, dev, ino uint64) string {
	return strconv.FormatInt(info.ModTime().UnixNano(), 10) + "/" + strconv.FormatInt(info.Size(), 10) + "/" + strconv.FormatUint(dev, 10) + "/" + strconv.FormatUint(ino, 10)
}

func validFileStamp(stamp string) bool {
	if stamp == "" || stamp == "missing" {
		return true
	}
	fields := strings.Split(stamp, "/")
	if len(fields) != 2 && len(fields) != 4 {
		return false
	}
	if _, err := strconv.ParseInt(fields[0], 10, 64); err != nil {
		return false
	}
	for _, field := range fields[1:] {
		if _, err := strconv.ParseUint(field, 10, 64); err != nil {
			return false
		}
	}
	return true
}

func (d *Daemon) prepareFileWait(ctx context.Context, cs *connState, p waitParams) (waitFunc, *verbError) {
	path, pattern := p.Path, p.Pattern
	if path == "" || !filepath.IsAbs(path) {
		return nil, invalidParam("path", "path is required for the file condition, and must be absolute")
	}
	path = filepath.Clean(path)
	if verr := d.fileWaitRefusal(cs, path); verr != nil {
		return nil, verr
	}
	var re *regexp.Regexp
	if pattern != "" {
		if len(pattern) > waitFileMaxPattern {
			return nil, invalidParam("pattern", "pattern is at most "+strconv.Itoa(waitFileMaxPattern)+" bytes")
		}
		var err error
		if re, err = regexp.Compile(pattern); err != nil {
			return nil, invalidParam("pattern", "invalid regular expression: "+err.Error())
		}
	}

	if p.Condition == waitChanged && pattern != "" {
		return nil, invalidParam("pattern", "Use file to match a pattern.")
	}
	if !validFileStamp(p.After) {
		return nil, invalidParam("after", "Give the original file stamp.")
	}
	return func() (any, *verbError) { return d.waitFileMatch(ctx, cs, path, p, re) }, nil
}

func (d *Daemon) waitFileMatch(ctx context.Context, cs *connState, path string, p waitParams, re *regexp.Regexp) (any, *verbError) {
	w := &fileWaiter{path: path, re: re, events: make(chan struct{}, 1)}
	defer w.close()
	if p.Condition == waitChanged {
		initial, _ := os.Stat(path)
		stamp := WaitFileStampAt(path, initial)
		w.after = p.After
		if w.after == "" || strings.Count(w.after, "/") == 1 && strings.HasPrefix(stamp, w.after+"/") {
			w.after = stamp
		}
	}
	existed := false
	for first := true; ; first = false {
		if ctx.Err() != nil {
			return nil, newVerbError(ErrVerbTimeout, "The wait ended. Try again.")
		}
		if verr := d.fileWaitRefusal(cs, path); verr != nil {
			return nil, verr
		}
		w.root = d.fileWaitRoot(cs)
		if err := w.watch(); err != nil {
			return nil, newVerbError(ErrVerbInternal, "cannot watch "+echoName(path)+": "+err.Error())
		}
		found, line := w.check(ctx)
		if first {
			existed = w.file != nil
		}
		if found {
			res := map[string]any{"path": path, "existed": existed}
			if re != nil {
				res["line"] = line
			}
			return waitMatched(p.Condition, res), nil
		}
		select {
		case <-ctx.Done():
			what := "to exist"
			if w.after != "" {
				what = "to change"
			}
			if re != nil {
				what = "to match " + echoName(p.Pattern)
			}
			return nil, hintedVerbError(ErrVerbTimeout, "timed out waiting for "+echoName(path)+" "+what, &VerbHint{
				Param:  "timeout",
				Detail: "Raise timeout (milliseconds), or check the path and the pattern.",
			})
		case <-w.events:
		}
	}
}

type fileWaiter struct {
	after  string
	path   string
	root   string
	re     *regexp.Regexp
	events chan struct{}

	dirs  []waitDirectory
	fileW *dirwatch.Watcher
	file  os.FileInfo
	off   int64
	carry []byte
}

func (w *fileWaiter) nudge() { dirwatch.Nudge(w.events) }

type waitDirectory struct {
	watcher *dirwatch.Watcher
	info    os.FileInfo
}

func (d *waitDirectory) close() {
	if d.watcher != nil {
		d.watcher.Close()
		d.watcher = nil
	}
}

func (d *waitDirectory) watch(path string, notify func()) error {
	for {
		dir, info := nearestDir(filepath.Dir(path))
		if d.watcher != nil && os.SameFile(info, d.info) {
			return nil
		}
		d.close()
		watcher, err := dirwatch.Watch(dir, notify)
		if err != nil {
			return err
		}
		d.watcher, d.info = watcher, info
	}
}

func (w *fileWaiter) watch() error {
	path := w.path
	seen := make(map[string]bool)
	for i := 0; ; i++ {
		if seen[path] || i > 40 {
			return errors.New("too many symbolic links. Check the path")
		}
		if i == len(w.dirs) {
			w.dirs = append(w.dirs, waitDirectory{})
		}
		if err := w.dirs[i].watch(path, w.nudge); err != nil {
			return err
		}
		target, err := os.Readlink(path)
		if err != nil {
			for j := i + 1; j < len(w.dirs); j++ {
				w.dirs[j].close()
			}
			w.dirs = w.dirs[:i+1]
			break
		}
		seen[path] = true
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	st, err := os.Stat(w.path)
	exists := err == nil && st.Mode().IsRegular()
	switch {
	case (w.re == nil && w.after == "") || !exists:
		if w.fileW != nil {
			w.fileW.Close()
			w.fileW = nil
		}
	case w.fileW == nil || w.file == nil || !os.SameFile(st, w.file):
		if w.fileW != nil {
			w.fileW.Close()
		}
		fw, err := dirwatch.WatchFile(w.path, w.nudge)
		if err != nil {
			return err
		}
		w.fileW = fw
	}
	return nil
}

func nearestDir(dir string) (string, os.FileInfo) {
	for {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir, st
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir, nil
		}
		dir = up
	}
}

func (w *fileWaiter) check(ctx context.Context) (bool, string) {
	st, err := os.Stat(w.path)
	if err != nil {
		w.file = nil
		return false, ""
	}
	if w.after != "" {
		w.file = st
		return WaitFileStampAt(w.path, st) != w.after, ""
	}
	if w.re == nil {
		w.file = st
		return true, ""
	}
	if !st.Mode().IsRegular() {
		return false, ""
	}
	if w.file == nil || !os.SameFile(st, w.file) || st.Size() < w.off {
		w.off, w.carry = 0, nil
	}
	w.file = st
	f, err := w.open()
	if err != nil {
		return false, ""
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(w.off, io.SeekStart); err != nil {
		return false, ""
	}
	buf := make([]byte, waitFileChunk)
	for ctx.Err() == nil {
		n, err := f.Read(buf)
		if n > 0 {
			w.off += int64(n)
			if line, ok := w.scan(ctx, buf[:n]); ok {
				return true, line
			}
		}
		if err != nil || n == 0 {
			break
		}
	}
	if ctx.Err() == nil && len(w.carry) > 0 && w.re.Match(w.carry) {
		return true, shownLine(w.carry)
	}
	return false, ""
}

func (w *fileWaiter) open() (*os.File, error) {
	if w.root == "" {
		f, _, err := openRegular(w.path)
		return f, err
	}
	rel, err := filepath.Rel(w.root, realPath(w.path))
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(w.root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, _, err := openRegularIn(fileFS{root: root, dir: w.root}, filepath.Join(w.root, rel))
	return f, err
}

func (w *fileWaiter) scan(ctx context.Context, data []byte) (string, bool) {
	for len(data) > 0 && ctx.Err() == nil {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			w.carry = append(w.carry, data...)
			if len(w.carry) > waitFileMaxLine {
				piece := w.carry
				w.carry = nil
				if w.re.Match(piece) {
					return shownLine(piece), true
				}
			}
			return "", false
		}
		line := data[:i]
		if len(w.carry) > 0 {
			line = slices.Concat(w.carry, line)
			w.carry = nil
		}
		data = data[i+1:]
		if w.re.Match(line) {
			return shownLine(line), true
		}
	}
	return "", false
}

func shownLine(b []byte) string {
	b = bytes.TrimRight(b, "\r")
	if len(b) > waitFileShownLine {
		b = b[:waitFileShownLine]
	}
	return string(bytes.ToValidUTF8(b, []byte("?")))
}

func (w *fileWaiter) close() {
	for i := range w.dirs {
		w.dirs[i].close()
	}
	if w.fileW != nil {
		w.fileW.Close()
	}
}
