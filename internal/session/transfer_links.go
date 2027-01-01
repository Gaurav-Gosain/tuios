package session

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

func (j *transferJob) skipLink(name string) {
	j.set(func(j *transferJob) {
		j.skippedCount++
		if len(j.skipped) < fileWalkSkippedMax {
			j.skipped = append(j.skipped, SkippedItem{Rel: name, Kind: "symlink"})
		}
	})
}

func (m *transferManager) attemptLink(ctx context.Context, j *transferJob, dst fileEnd, info statResult, target string) error {
	st, err := dst.stat(ctx, target)
	if err != nil {
		return classify(err)
	}
	name := transferName(j.src.Path)
	if !info.links || (!dst.local() && !st.links) || j.opts.Move {
		j.skipLink(name)
		return nil
	}
	dir, base := path.Dir(target), path.Base(target)
	if dst.local() {
		dir, base = filepath.Dir(target), filepath.Base(target)
	}
	if !safeRel(base) {
		return permanent(ErrVerbInvalidParams, "Choose a file name for the link.")
	}
	if j.opts.Mkdir {
		if err := dst.mkdir(ctx, dir); err != nil {
			return classify(err)
		}
	}
	action := j.opts.Conflict
	if st.exists && action == "ask" {
		choices, err := m.ask(ctx, j, []ConflictItem{{Rel: name, Path: target}})
		if err != nil {
			return err
		}
		action = choices[name]
	}
	out, err := dst.openTreeWrite(ctx, dir, j.id)
	if err != nil {
		return classify(err)
	}
	defer out.close()
	stop := context.AfterFunc(ctx, out.close)
	defer stop()
	bw := bufio.NewWriter(out.w)
	if err := writeTreeLine(bw, treeHeader{Kind: "symlink", Rel: base, Link: info.link, Conflict: keepAction(action), Label: j.opts.Label, Hold: j.opts.Hold}); err != nil {
		return classify(err)
	}
	if err := writeTreeLine(bw, treeHeader{End: true}); err != nil {
		return classify(err)
	}
	if err := bw.Flush(); err != nil {
		return classify(err)
	}
	var a treeAck
	if err := readTreeLine(out.r, &a); err != nil {
		return classify(err)
	}
	if a.Code != "" {
		return permanent(a.Code, a.Error)
	}
	if a.Rel != base {
		return permanent(ErrVerbInternal, "The receiver did not confirm the link. Try again.")
	}
	j.set(func(j *transferJob) {
		j.files = 1
		j.final = a.Path
	})
	m.noteFileResult(j, name, action, a.Skipped, a.SHA256)
	return nil
}

func (d *Daemon) putCopyLink(acc access, rd *realDirs, p string, h treeHeader) treeAck {
	a := treeAck{Rel: h.Rel}
	fail := func(v *verbError) treeAck {
		a.Code, a.Error = v.Code, v.Message
		return a
	}
	if h.Size != 0 || len(h.Link) == 0 || isPartName(filepath.Base(p)) {
		return fail(invalidParam("link", "Choose a valid link and file name."))
	}
	if v := checkKeepLabel(h.Label); v != nil {
		return fail(v)
	}
	f, v := d.copyWriteFS(acc, rd, p)
	if v != nil {
		return fail(v)
	}
	defer f.Close()
	final := f.confine(p)
	target := string(h.Link)
	if h.Conflict == "keep-both" {
		if _, err := f.Lstat(final); err == nil {
			final = freeNameIn(f, final, h.Label)
		}
	}
	if v := d.heldAgainst(final, h.Hold); v != nil {
		return fail(v)
	}
	if v := d.claimLinkEntries(acc.cs, 1); v != nil {
		return fail(v)
	}
	err := f.at(final, func(parent *os.Root, base string) error {
		err := parent.Symlink(target, base)
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		if old, e := parent.Readlink(base); e == nil && old == target {
			return nil
		}
		switch h.Conflict {
		case "skip":
			a.Skipped = true
			return nil
		case "replace":
			tmp := ".tuios-link-" + newTransferID()
			if err := parent.Symlink(target, tmp); err != nil {
				return err
			}
			if err := parent.Rename(tmp, base); err != nil {
				_ = parent.Remove(tmp)
				return err
			}
			return nil
		}
		return err
	})
	if err != nil {
		return fail(fileError("copy the link", p, err))
	}
	sum := sha256.Sum256(h.Link)
	a.Path, a.SHA256 = final, hex.EncodeToString(sum[:])
	return a
}

func (d *Daemon) copyWriteFS(a access, rd *realDirs, paths ...string) (fileFS, *verbError) {
	f, v := d.accWriteFSIn(a, rd, paths...)
	if v != nil {
		return fileFS{}, v
	}
	if rd != nil && rd.tree != nil {
		if err := f.useFolder(rd.tree, rd.tree.Name()); err != nil {
			f.Close()
			return fileFS{}, fileError("open", rd.tree.Name(), err)
		}
	}
	if f.root == nil {
		f.dir = volumeRoot(paths[0])
		root, err := os.OpenRoot(f.dir)
		if err != nil {
			return fileFS{}, fileError("open", f.dir, err)
		}
		f.root = root
	}
	if f.held == nil {
		f.held = &heldDir{}
	}
	f.copyPath = rd != nil
	for _, p := range paths {
		if !pathUnder(f.confine(p), f.dir) {
			f.Close()
			return fileFS{}, fileError("copy", p, pathroot.ErrLink)
		}
	}
	return f, nil
}

func (d *Daemon) allNamesReadable(cs *connState, tree *fileFS, f *os.File, fi fs.FileInfo, n uint64) bool {
	stamp := fileIDOf(fi)
	if stamp.ctime == 0 || n > fileWalkMax {
		return false
	}
	denied := d.linkWalkDenied(cs)
	parents := map[string][]fs.FileInfo{}
	var found uint64
	left := fileWalkMax
	err := fs.WalkDir(tree.root.FS(), ".", func(rel string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		left--
		if left < 0 {
			return fs.SkipAll
		}
		if e.IsDir() && denied != nil && denied(filepath.Join(tree.dir, filepath.FromSlash(rel))) {
			return fs.SkipDir
		}
		if !e.Type().IsRegular() {
			return nil
		}
		other, err := e.Info()
		if err != nil || !os.SameFile(fi, other) {
			return nil
		}
		name := filepath.FromSlash(rel)
		if d.checkLinkRead(cs, filepath.Join(tree.dir, name)) != nil {
			return fs.ErrPermission
		}
		dir, base, err := pathroot.OpenParent(tree.root, name)
		if err != nil {
			return err
		}
		defer func() { _ = dir.Close() }()
		parent, err := dir.Stat(".")
		if err != nil {
			return err
		}
		entry, err := dir.Lstat(base)
		if err != nil || !os.SameFile(entry, fi) {
			return fs.ErrPermission
		}
		for _, prior := range parents[base] {
			if os.SameFile(prior, parent) {
				return fs.ErrPermission
			}
		}
		parents[base] = append(parents[base], parent)
		found++
		if found == n {
			return fs.SkipAll
		}
		return nil
	})
	now, statErr := f.Stat()
	return err == nil && found == n && statErr == nil && fileIDOf(now) == stamp
}

func (j *transferJob) busyTarget() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.namedTarget != "" && j.dst.Host != "" {
		return j.namedTarget
	}
	return j.target
}

func (e fileEnd) namedStat(ctx context.Context, name string, j *transferJob) (statResult, error) {
	st, err := e.stat(ctx, name)
	if err != nil {
		return statResult{}, err
	}
	if e.local() {
		p, v := expandPath(name)
		if v != nil {
			return statResult{}, callError(v)
		}
		if resolved := realPath(p); resolved != p {
			st.resolved = resolved
		}
	}
	if st.resolved == "" {
		return st, nil
	}
	if st.protected != "" {
		return statResult{}, permanent(ErrVerbForbidden, "The link leads to a protected path. Choose another destination.")
	}
	if !e.local() && j.opts.PaneRoot != "" && !underTilde(st.resolved) {
		return statResult{}, permanent(ErrVerbForbidden, "The link leads outside the home folder. Choose a folder inside it.")
	}
	next, err := e.stat(ctx, st.resolved)
	if err != nil {
		return statResult{}, err
	}
	if next.protected != "" || next.resolved != "" {
		return statResult{}, permanent(ErrVerbForbidden, "The link leads to a protected path or changed during the copy. Check the link.")
	}
	next.resolved = st.resolved
	return next, nil
}

func (e *fileEnd) namedSource(ctx context.Context, j *transferJob) (statResult, error) {
	e.source = j.src.Path
	if j.opts.Move {
		return e.stat(ctx, e.source)
	}
	if j.resolvedSource != "" {
		e.source = j.resolvedSource
		return e.stat(ctx, e.source)
	}
	st, err := e.namedStat(ctx, e.source, j)
	if err == nil && st.resolved != "" {
		e.source = st.resolved
		j.resolvedSource = e.source
	}
	return st, err
}

func copyFolderLink(p string) string {
	return echoName(p) + " is a symbolic link. Remove the link or choose another destination folder."
}
