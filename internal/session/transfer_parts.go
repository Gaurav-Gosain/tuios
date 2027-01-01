package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

func (m *transferManager) copyWithPart(ctx context.Context, j *transferJob, src, dst fileEnd, fc fileCopy) (string, bool, string, error) {
	if err := m.trackPart(ctx, j, dst, fc.to); err != nil {
		return "", false, "", err
	}
	final, skipped, sum, err := m.copyFile(ctx, j, src, dst, fc)
	if err == nil {
		m.forgetPart(j, fc.to)
	}
	return final, skipped, sum, err
}

func (m *transferManager) partOwnerDir(j *transferJob, target string) string {
	peer := "local"
	if j.opts.Link != nil {
		peer = "link:" + j.opts.Link.Peer
	}
	key := sha256.Sum256([]byte(m.socket() + "\x00" + peer + "\x00" + j.opts.PaneRoot + "\x00" + j.src.Host + "\x00" + j.src.Path + "\x00" + j.dst.Host + "\x00" + target))
	return filepath.Join(m.journal(), "owners", hex.EncodeToString(key[:]))
}

func (m *transferManager) trackPart(ctx context.Context, j *transferJob, dst fileEnd, target string) error {
	dir := m.partOwnerDir(j, target)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		id := e.Name()
		if id == j.id || len(id) != 12 || checkPartID(id) != nil || !e.Type().IsRegular() {
			continue
		}
		if err := m.reapPart(ctx, dst, target, dir, id); err != nil {
			return err
		}
	}
	j.partMu.Lock()
	defer j.partMu.Unlock()
	j.set(func(j *transferJob) { j.partTarget = target })
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, j.id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = file.WriteString(target)
	return errors.Join(err, file.Close())
}

func (m *transferManager) reapPart(ctx context.Context, dst fileEnd, target, dir, id string) error {
	if old := m.get(id); old != nil {
		old.partMu.Lock()
		defer old.partMu.Unlock()
		if !transferEnded(old.getState()) {
			return nil
		}
	}
	if err := dst.discardPart(ctx, target, id); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, id))
	return nil
}

func (m *transferManager) forgetPart(j *transferJob, target string) {
	dir := m.partOwnerDir(j, target)
	_ = os.Remove(filepath.Join(dir, j.id))
	_ = os.Remove(dir)
	j.set(func(j *transferJob) { j.partTarget = "" })
}

func (e fileEnd) discardPart(ctx context.Context, target, id string) error {
	return errors.Join(e.abort(ctx, target, id), e.abort(ctx, target, id+rangedPartTag))
}

func (m *transferManager) abortParts(j *transferJob) {
	j.partMu.Lock()
	defer j.partMu.Unlock()
	j.mu.Lock()
	target := j.partTarget
	j.mu.Unlock()
	if target == "" {
		return
	}
	ctx, cancel := context.WithTimeout(m.d.ctx, 10*time.Second)
	defer cancel()
	dst := m.end(j, j.dst.Host)
	if err := dst.discardPart(ctx, target, j.id); err != nil {
		LogBasic("Transfer %s could not remove its part. Copy the file again to retry. %v", j.id, err)
		return
	}
	m.forgetPart(j, target)
}

func (f fileFS) discardPart(name string) error {
	fi, err := f.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errNotRegular
	}
	return f.Remove(name)
}

func (m *transferManager) restorePartTargets() {
	root := filepath.Join(m.journal(), "owners")
	dirs, _ := os.ReadDir(root)
	for _, entry := range dirs {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		files, _ := os.ReadDir(dir)
		for _, file := range files {
			j := m.get(file.Name())
			if j == nil || !file.Type().IsRegular() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, file.Name()))
			target := string(data)
			if err == nil && target != "" && m.partOwnerDir(j, target) == dir {
				j.set(func(j *transferJob) { j.partTarget = target })
			}
		}
	}
}

func removeStalePart(dir, name string, fi fs.FileInfo) bool {
	root, err := openRealDir(dir, false)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(name, os.O_RDONLY|oNoFollow|oNonBlock, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	if claimStalePart(f) != nil {
		return false
	}
	now, err := f.Stat()
	if err != nil || !os.SameFile(now, fi) || !now.ModTime().Equal(fi.ModTime()) {
		return false
	}
	return root.Remove(name) == nil
}
