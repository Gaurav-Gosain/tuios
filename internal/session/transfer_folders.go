package session

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

type copyFolderKey struct {
	peer, id string
}

func folderKey(cs *connState, id string) copyFolderKey {
	var peer string
	if cs != nil && cs.viaLink {
		peer = linkPeerKey(cs)
	}
	if len(id) == 12+len(rangedPartTag) && id[12:] == rangedPartTag {
		id = id[:12]
	}
	return copyFolderKey{peer, id}
}

func (d *Daemon) holdCopyFolder(a access, dir, id string) (func(), *verbError) {
	for {
		if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) || filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	f, v := d.copyWriteFS(a, nil, filepath.Join(dir, "tuios-tree"))
	if v != nil {
		return nil, v
	}
	defer f.Close()
	root, err := openRealDir(dir, false)
	if err != nil {
		return nil, fileError("open the destination folder", dir, err)
	}
	m := d.transfers
	key := folderKey(a.cs, id)
	if _, exists := m.folders.LoadOrStore(key, root); exists {
		_ = root.Close()
		return nil, newVerbError(ErrVerbBusy, "The previous copy still has the folder open. Try again.")
	}
	return func() {
		m.folders.CompareAndDelete(key, root)
		_ = root.Close()
	}, nil
}

func (d *Daemon) pinFolder(cs *connState, dir, id string) (any, *verbError) {
	if cs == nil || cs.conn == nil || len(id) != 12 || checkPartID(id) != nil {
		return nil, invalidParam("pin", "Supply the ID of the copy.")
	}
	release, v := d.holdCopyFolder(access{cs: cs}, dir, id)
	if v != nil {
		return nil, v
	}
	cs.abandon = release
	cs.takeover = func(br *bufio.Reader) {
		defer release()
		_ = cs.conn.SetDeadline(time.Time{})
		_, _ = br.ReadByte()
		_ = cs.conn.Close()
	}
	return map[string]any{"path": dir, "exists": true}, nil
}

func (e fileEnd) holdFolder(ctx context.Context, j *transferJob) (func(), error) {
	if e.local() {
		release, v := e.d.holdCopyFolder(e.acc, j.pinDir, j.id)
		if v != nil {
			return nil, callError(v)
		}
		return release, nil
	}
	c, err := e.dial(ctx, false)
	if err != nil {
		return nil, err
	}
	if _, err := c.call(ctx, "file-stat", map[string]any{"path": j.pinDir, "pin": j.id}, 30*time.Second); err != nil {
		_ = c.Close()
		return nil, err
	}
	return func() { _ = c.Close() }, nil
}

func (e fileEnd) folderOf(name string, isDir bool) string {
	if isDir {
		return name
	}
	if e.local() {
		return filepath.Dir(name)
	}
	return path.Dir(name)
}

func (f *fileFS) useFolder(root *os.Root, dir string) error {
	dir = filepath.Clean(dir)
	if f.root != nil && !pathUnder(dir, f.dir) {
		return nil
	}
	child, err := root.OpenRoot(".")
	if err != nil {
		return err
	}
	if f.root != nil {
		_ = f.root.Close()
	}
	f.root, f.dir = child, dir
	return nil
}

func (d *Daemon) openCopyTree(cs *connState, dir, id string) (*os.Root, error) {
	if d != nil && d.transfers != nil {
		if pinned, ok := d.transfers.folders.Load(folderKey(cs, id)); ok {
			root := pinned.(*os.Root)
			rel, ok := pathroot.Within(root.Name(), dir)
			if !ok {
				return nil, pathroot.ErrLink
			}
			r, _, err := pathroot.OpenParent(root, filepath.Join(rel, "_"))
			return r, err
		}
	}
	return openRealDir(dir, false)
}
