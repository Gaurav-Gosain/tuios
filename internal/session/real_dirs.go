package session

import (
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type realDirs struct {
	tree    *os.Root
	stage   *os.Root
	at      time.Time
	dirs    map[string]string
	rootsOK bool
	home    string
	roots   []string
	lpOK    bool
	lp      linkPrivate
	dropOK  bool
	drop    string
	dropErr error
}

func (r *realDirs) fresh() {
	if time.Since(r.at) < denyKeysTTL {
		return
	}
	r.at = time.Now()
	clear(r.dirs)
	r.rootsOK, r.lpOK, r.dropOK = false, false, false
}

func (r *realDirs) dir(p string) string {
	if r == nil {
		return realPath(p)
	}
	r.fresh()
	if v, ok := r.dirs[p]; ok {
		return v
	}
	v := realPath(p)
	if r.dirs == nil {
		r.dirs = map[string]string{}
	}
	r.dirs[p] = v
	return v
}

func (r *realDirs) parent(p string) string {
	if r == nil {
		return realParent(p)
	}
	dir, base := filepath.Split(p)
	if base == "" {
		return r.dir(p)
	}
	return filepath.Join(r.dir(filepath.Clean(dir)), base)
}

func (r *realDirs) path(p string) string {
	if r == nil {
		return realPath(p)
	}
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return realPath(p)
	}
	return r.parent(p)
}

func (r *realDirs) writeRoots(d *Daemon, policy config.LinkPolicy) (string, []string) {
	if r == nil {
		return d.linkWriteRoots(policy)
	}
	r.fresh()
	if !r.rootsOK {
		r.home, r.roots = d.linkWriteRoots(policy)
		r.rootsOK = true
	}
	return r.home, r.roots
}

func (r *realDirs) privateDirs(d *Daemon) linkPrivate {
	if r == nil {
		return d.linkPrivateDirs()
	}
	r.fresh()
	if !r.lpOK {
		r.lp, r.lpOK = d.linkPrivateDirs(), true
	}
	return r.lp
}

func (r *realDirs) dropRoot(d *Daemon) (string, error) {
	if r == nil {
		return d.dropRoot()
	}
	r.fresh()
	if !r.dropOK {
		r.drop, r.dropErr = d.dropRoot()
		r.dropOK = true
	}
	return r.drop, r.dropErr
}
