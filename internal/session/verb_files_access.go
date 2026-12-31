package session

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/filetrash"
)

// ErrVerbNoTrash says the machine has no trash tuios can use, so a delete
// there is for good.
const ErrVerbNoTrash = "no_trash"

type linkAccess struct {
	Files bool     `json:"files"`
	Write bool     `json:"write"`
	Roots []string `json:"roots,omitempty"`
}

func (d *Daemon) linkAccessOf(cs *connState, dir string) linkAccess {
	policy := d.linkPolicy(cs)
	if !policy.Allows(config.LinkAllowFiles) {
		return linkAccess{}
	}
	home, _ := d.linkWriteRoots(policy)
	a := linkAccess{Files: true}
	real := realPath(dir)
	if homeFiles(policy) {
		raw, _ := os.UserHomeDir()
		a.Roots = []string{"~"}
		a.Write = plainLinkPath(dir) && pathUnder(real, home) && !homeHidden(dir, raw) && !homeHidden(real, home) && !gitControl(real) && !gitControl(dir) && !linkDenyKeys(real, home, d.linkPrivateDirs()).covers(real)
		if personalFiles(cs, policy) {
			a.Roots = []string{volumeRoot(real)}
			a.Write = plainLinkPath(dir)
		}
		return a
	}
	denied := !plainLinkPath(dir) || linkDenyKeys(real, home, d.linkPrivateDirs()).covers(real)
	for _, r := range linkRootPaths(policy) {
		a.Roots = append(a.Roots, tildePath(r, home))
		if !denied && pathUnder(real, r) {
			a.Write = true
		}
	}
	return a
}

func (d *Daemon) trashOpen(cs *connState) filetrash.Open {
	if cs == nil || !cs.viaLink {
		return nil
	}
	return func(path string, do func(dir *os.Root, name string) error) error {
		fsys, verr := d.linkWriteFS(cs, path)
		if verr != nil {
			return callError(verr)
		}
		defer fsys.Close()
		return fsys.at(fsys.confine(path), do)
	}
}

func (d *Daemon) verbFileTrash(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Paths []string `json:"paths"`
		Hold  string   `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if len(p.Paths) == 0 {
		return nil, invalidParam("paths", "name at least one path")
	}
	if !filetrash.Available() {
		return nil, newVerbError(ErrVerbNoTrash, "trash: this machine has no trash")
	}
	paths := make([]string, 0, len(p.Paths))
	for _, raw := range p.Paths {
		path, verr := expandPath(raw)
		if verr != nil {
			return nil, verr
		}
		fsys, verr := d.linkWriteFS(cs, path)
		if verr != nil {
			return nil, verr
		}
		fsys.Close()
		if verr := d.heldAgainst(path, p.Hold); verr != nil {
			return nil, verr
		}
		paths = append(paths, path)
	}
	got, err := filetrash.PutUndoable(paths, time.Now(), d.trashOpen(cs))
	out := map[string]any{"trashed": got}
	if err != nil {
		if len(got) == 0 {
			return nil, fileError("trash", paths[0], err)
		}
		out["error"] = fileError("trash", "", err).Message
	}
	return out, nil
}

func (d *Daemon) verbFileUntrash(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		File string `json:"file"`
		To   string `json:"to"`
		Hold string `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	to, verr := expandPath(p.To)
	if verr != nil {
		return nil, verr
	}
	file, verr := expandPath(p.File)
	if verr != nil {
		return nil, verr
	}
	fsys, verr := d.linkWriteFS(cs, to)
	if verr != nil {
		return nil, verr
	}
	fsys.Close()
	if verr := d.heldAgainst(to, p.Hold); verr != nil {
		return nil, verr
	}
	if err := filetrash.Restore(file, to, d.trashOpen(cs)); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, newVerbError(ErrVerbFileExists, "untrash: "+echoName(to)+" is there now")
		}
		return nil, fileError("untrash", to, err)
	}
	return map[string]any{"path": to}, nil
}
