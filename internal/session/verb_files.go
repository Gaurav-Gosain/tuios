package session

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

// Error codes of the file verbs.
const (
	// ErrVerbNoFile is a path that does not exist.
	ErrVerbNoFile = "no_file"
	// ErrVerbFileExists is a destination that exists, for a call that was
	// told not to replace it.
	ErrVerbFileExists = "file_exists"
	// ErrVerbNoPermission is a path this machine's user may not read or
	// change.
	ErrVerbNoPermission = "no_permission"
	// ErrVerbHashMismatch is a part file whose bytes are not the bytes the
	// sender hashed. The part is removed and the copy starts again.
	ErrVerbHashMismatch = "hash_mismatch"
	// ErrVerbCrossDevice is a rename between two file systems, which only a
	// copy can do.
	ErrVerbCrossDevice = "cross_device"
	// ErrVerbDiskFull is a write the disk had no room for.
	ErrVerbDiskFull = "disk_full"
)

const partSuffix = ".tuios-part"

const partIDMax = 32

func checkPartID(id string) *verbError {
	if len(id) > partIDMax {
		return invalidParam("part_id", "a part id is at most 32 hex digits")
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return invalidParam("part_id", "a part id is hex digits, 0-9 and a-f")
		}
	}
	return nil
}

func isPartName(name string) bool {
	return strings.HasPrefix(name, ".") && (strings.HasSuffix(name, partSuffix) || strings.Contains(name, partSuffix+"-"))
}

const (
	fileListDefault = 500
	fileListMax     = 5000
	fileScanMax     = 50000
)

const fileReadMax = 4 << 20

// FileInfo is one file as the file verbs describe it.
type FileInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Kind is file, dir, symlink or other. A link's target kind is in
	// LinkKind, so a link to a folder can be opened as one.
	Kind     string `json:"kind"`
	LinkKind string `json:"link_kind,omitempty"`
	Link     string `json:"link,omitempty"`
	Size     int64  `json:"size"`
	// MTime is the modification time in Unix milliseconds.
	MTime int64 `json:"mtime"`
	// Mode is the permission string ls prints: drwxr-xr-x. Perm is the
	// permission bits as a number, for a copy to keep.
	Mode   string `json:"mode"`
	Perm   uint32 `json:"perm"`
	Hidden bool   `json:"hidden,omitempty"`
}

func kindOf(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "dir"
	case m&fs.ModeSymlink != 0:
		return "symlink"
	case m.IsRegular():
		return "file"
	default:
		return "other"
	}
}

func describe(path string, fi fs.FileInfo) FileInfo {
	out := FileInfo{
		Name:   fi.Name(),
		Path:   path,
		Kind:   kindOf(fi.Mode()),
		Size:   fi.Size(),
		MTime:  fi.ModTime().UnixMilli(),
		Mode:   fi.Mode().String(),
		Perm:   uint32(fi.Mode().Perm()),
		Hidden: strings.HasPrefix(fi.Name(), "."),
	}
	if out.Kind == "symlink" {
		if target, err := os.Readlink(path); err == nil {
			out.Link = target
		}
		if ti, err := os.Stat(path); err == nil {
			out.LinkKind = kindOf(ti.Mode())
			if ti.Mode().IsRegular() {
				out.Size = ti.Size()
			}
		}
	}
	return out
}

func expandPath(p string) (string, *verbError) {
	if p == "" || p == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", newVerbError(ErrVerbInternal, "this machine has no home folder")
		}
		return home, nil
	}
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", newVerbError(ErrVerbInternal, "this machine has no home folder")
		}
		p = filepath.Join(home, p[2:])
	}
	if strings.ContainsRune(p, 0) {
		return "", invalidParam("path", "a path cannot hold a NUL byte")
	}
	if !filepath.IsAbs(p) {
		return "", invalidParam("path", "give an absolute path, or one that starts with ~: "+echoName(p))
	}
	return filepath.Clean(p), nil
}

var errNotRegular = errors.New("not a regular file")

func openRegular(path string) (*os.File, fs.FileInfo, error) {
	return openRegularIn(fileFS{}, path)
}

func openRegularIn(fsys fileFS, path string) (*os.File, fs.FileInfo, error) {
	f, err := fsys.OpenFile(path, os.O_RDONLY|oNonBlock, 0)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		if fi.IsDir() {
			return nil, fi, &fs.PathError{Op: "read", Path: path, Err: syscall.EISDIR}
		}
		return nil, fi, &fs.PathError{Op: "read", Path: path, Err: errNotRegular}
	}
	return f, fi, nil
}

func fileError(what, path string, err error) *verbError {
	var refused *VerbCallError
	switch {
	case errors.As(err, &refused):
		return newVerbError(refused.Code, refused.Message)
	case errors.Is(err, errLinkDenied):
		return newVerbError(ErrVerbForbidden, what+": tuios does not let a linked machine change "+echoName(path)+". It is a protected path, or a folder that holds one")
	case errors.Is(err, pathroot.ErrLink):
		return newVerbError(ErrVerbForbidden, what+": "+echoName(path)+" goes through a link that changed or that leads nowhere, so tuios stopped. Check the link, then try again")
	case errors.Is(err, errNotRegular):
		return newVerbError(ErrVerbInvalidParams, what+": "+echoName(path)+" is not a regular file, so tuios does not read or write it")
	case errors.Is(err, errHardLinked):
		return newVerbError(ErrVerbForbidden, what+": "+echoName(path)+" has other names (hard links), so tuios does not write it. Remove it, then copy again")
	case errors.Is(err, syscall.EISDIR):
		return newVerbError(ErrVerbInvalidParams, what+": "+echoName(path)+" is a folder")
	case errors.Is(err, fs.ErrNotExist):
		return newVerbError(ErrVerbNoFile, what+": "+echoName(path)+" does not exist")
	case errors.Is(err, fs.ErrPermission):
		return newVerbError(ErrVerbNoPermission, what+": no permission for "+echoName(path))
	case errors.Is(err, fs.ErrExist):
		return newVerbError(ErrVerbFileExists, what+": "+echoName(path)+" already exists")
	case errors.Is(err, syscall.EXDEV):
		return newVerbError(ErrVerbCrossDevice, what+": "+echoName(path)+" is on another disk")
	case errors.Is(err, syscall.ENOSPC):
		return newVerbError(ErrVerbDiskFull, what+": the disk is full")
	default:
		return newVerbError(ErrVerbInternal, what+": "+err.Error())
	}
}

func missingCopyFolder(path string) string {
	return "The folder " + echoName(path) + " does not exist. Run tuios cp with --mkdir to create it."
}

func (d *Daemon) openCopyFolder(cs *connState, fsys fileFS, dir, hold string) *verbError {
	if d.missingReceiveFolder(cs, dir) {
		if verr := d.prepareCopyDir(cs, fsys, dir, hold); verr != nil {
			return verr
		}
		if err := fsys.MkdirAll(fsys.confineDir(dir), 0o755); err != nil {
			return fileError("make the folder", dir, err)
		}
	}
	return fsys.checkCopyFolder(dir)
}

func (d *Daemon) missingReceiveFolder(cs *connState, dir string) bool {
	if cs == nil || !cs.viaLink {
		return false
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	policy := d.linkPolicy(cs)
	folders := linkRootPaths(policy)
	if homeFiles(policy) && len(folders) > 0 {
		folders = append(folders, filepath.Dir(folders[0]))
	}
	return slices.Contains(folders, realPath(filepath.Clean(dir)))
}

func (fsys fileFS) checkCopyFolder(dir string) *verbError {
	fi, err := fsys.Stat(fsys.confineDir(dir))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return newVerbError(ErrVerbNoFile, missingCopyFolder(dir))
	case err != nil:
		return fileError("write", dir, err)
	case !fi.IsDir():
		return newVerbError(ErrVerbNoFile, echoName(dir)+" is not a folder. Choose a folder for the copy.")
	}
	return nil
}

func openPart(fsys fileFS, part string) (*os.File, error) {
	f, err := openPartMode(fsys, part, false)
	if err == nil {
		if err := holdPartFile(f); err != nil {
			_ = f.Close()
			return nil, &fs.PathError{Op: "lock", Path: part, Err: err}
		}
	}
	return f, err
}

func openPartMode(fsys fileFS, part string, exclusive bool) (*os.File, error) {
	notRegular := &fs.PathError{Op: "write", Path: part, Err: errNotRegular}
	flags := os.O_CREATE | os.O_WRONLY | oNoFollow | oNonBlock
	if exclusive {
		flags |= os.O_EXCL
	}
	f, err := fsys.OpenFile(part, flags, 0o600)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, notRegular
		}
		if fsys.link && errors.Is(err, pathroot.ErrLink) {
			if li, lerr := fsys.Lstat(part); lerr != nil || li.Mode().IsRegular() {
				return nil, err
			}
		}
		if li, lerr := fsys.Lstat(part); lerr == nil && !li.Mode().IsRegular() {
			return nil, notRegular
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	li, err := fsys.Lstat(part)
	if err != nil || !fi.Mode().IsRegular() || !li.Mode().IsRegular() || !os.SameFile(fi, li) {
		_ = f.Close()
		return nil, notRegular
	}
	if n, err := fileLinks(f); err != nil || n > 1 {
		_ = f.Close()
		return nil, &fs.PathError{Op: "write", Path: part, Err: errHardLinked}
	}
	return f, nil
}

var errHardLinked = errors.New("the file has other names (hard links), so tuios does not write it")

func partPath(dst, id string) string {
	name := "." + filepath.Base(dst) + partSuffix
	if id != "" {
		name += "-" + id
	}
	return filepath.Join(filepath.Dir(dst), name)
}

func (d *Daemon) copyFS(acc access, rd *realDirs, path, id string) (fileFS, *verbError) {
	return d.preparePart(acc, rd, path, id, "")
}

func (d *Daemon) preparePart(acc access, rd *realDirs, path, id, confirmed string) (fileFS, *verbError) {
	f, v := d.prepareStaging(acc, rd, path, id, confirmed)
	if v != nil || rd != nil || d == nil || d.transfers == nil {
		return f, v
	}
	if pinned, ok := d.transfers.folders.Load(folderKey(acc.cs, id)); ok {
		root := pinned.(*os.Root)
		if !pathUnder(path, root.Name()) {
			f.Close()
			return fileFS{}, fileError("copy", path, pathroot.ErrLink)
		}
		if err := f.useFolder(root, root.Name()); err != nil {
			f.Close()
			return fileFS{}, fileError("open", path, err)
		}
		f.copyPath = true
	}
	return f, nil
}

func (d *Daemon) prepareStaging(acc access, rd *realDirs, path, id, confirmed string) (fileFS, *verbError) {
	var fsys fileFS
	var verr *verbError
	if confirmed != "" {
		fsys, verr = d.openWriteRoots(acc.cs, rd, confirmed, path)
		fsys.copyPath = true
	} else {
		fsys, verr = d.copyWriteFS(acc, rd, path)
	}
	if verr != nil {
		return fileFS{}, verr
	}
	part := partPath(path, id)
	cs := acc.cs
	drop := false
	if cs != nil && cs.viaLink {
		root := rd.privateDirs(d).drop
		drop = root != "" && pathUnder(fsys.confine(path), root)
	}
	if d == nil || d.transfers == nil || d.transfers.parts == nil || drop || acc.pane != "" {
		fsys.Close()
		return d.copyWriteFS(acc, rd, path, part)
	}
	dir := filepath.Join(d.transfers.journal(), "parts")
	if rd != nil && rd.stage != nil {
		dir = rd.stage.Name()
	} else {
		if err := os.MkdirAll(dir, 0700); err != nil {
			fsys.Close()
			return fileFS{}, fileError("prepare the copy", path, err)
		}
		dir = realPath(dir)
	}
	target := fsys.confine(path)
	if !sameCopyVolume(target, dir, fsKey) {
		fsys.Close()
		return d.copyWriteFS(acc, rd, path, part)
	}
	var r *os.Root
	if rd != nil {
		r = rd.stage
	}
	if r == nil {
		var err error
		r, err = openRealDir(dir, false)
		if err != nil {
			fsys.Close()
			return fileFS{}, fileError("prepare the copy", path, err)
		}
		if rd != nil {
			rd.stage = r
		}
	}
	owner := "local"
	if cs != nil && cs.viaLink {
		owner = "link:" + linkPeerKey(cs)
	}
	digest := sha256.Sum256([]byte(owner + "\x00" + target))
	fsys.rd = rd
	fsys.stage = r
	fsys.part = partPath(filepath.Join(dir, hex.EncodeToString(digest[:])), id)
	return fsys, nil
}

func sameCopyVolume(target, dir string, device func(string) string) bool {
	parent := filepath.Dir(target)
	for {
		if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) || parent == filepath.Dir(parent) {
			break
		}
		parent = filepath.Dir(parent)
	}
	return device(parent) == device(dir)
}

func (f fileFS) partName(path, id string) string {
	if f.stage != nil {
		return f.part
	}
	return f.confine(partPath(path, id))
}

func (f fileFS) publishPart(part, final string, replace bool) error {
	if f.stage == nil && replace {
		return f.Rename(part, final)
	}
	publish := func(dst *os.Root, name string) error {
		src := f.stage
		if src == nil {
			src = dst
		}
		if replace {
			return pathroot.RenameAcross(src, filepath.Base(part), dst, name)
		}
		if src == dst {
			if err := dst.Link(filepath.Base(part), name); err != nil {
				return err
			}
			return dst.Remove(filepath.Base(part))
		}
		return pathroot.PublishAcross(src, filepath.Base(part), dst, name)
	}
	if f.root == nil {
		dst, err := os.OpenRoot(filepath.Dir(final))
		if err != nil {
			return err
		}
		defer func() { _ = dst.Close() }()
		return publish(dst, filepath.Base(final))
	}
	if f.held == nil {
		a, err := f.rel(part)
		if err != nil {
			return err
		}
		b, err := f.rel(final)
		if err != nil {
			return err
		}
		if err := f.root.Link(a, b); err != nil {
			return err
		}
		return f.Remove(part)
	}
	return f.at(final, publish)
}

func (d *Daemon) verbFileStat(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path       string   `json:"path"`
		Pin        string   `json:"pin"`
		Part       bool     `json:"part"`
		PartID     string   `json:"part_id"`
		RelationTo string   `json:"relation_to"`
		Names      []string `json:"names"`
		Hold       *string  `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := checkPartID(p.PartID); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	if p.Pin != "" {
		return d.pinFolder(cs, path, p.Pin)
	}
	protected := d.protectedFile(cs, path)
	if protected != "" && p.Part {
		return map[string]any{"path": path, "size": 0, "exists": false}, nil
	}
	if verr := d.checkLinkRead(cs, path); verr != nil && (protected == "" || p.Names != nil || p.RelationTo != "") {
		return nil, verr
	}
	if p.Names != nil {
		return d.fileStatNames(cs, path, p.Names)
	}
	out := map[string]any{"path": path, "links": true}
	if !p.Part && p.Hold == nil && p.RelationTo == "" {
		if resolved := realPath(path); resolved != path {
			if protected == "" {
				if v := d.checkLinkRead(cs, resolved); v != nil {
					return nil, v
				}
			}
			home, _ := os.UserHomeDir()
			out["resolved"] = tildePath(resolved, realPath(home))
		}
	}
	if protected != "" {
		out["protected"] = protected
	}
	if p.RelationTo != "" {
		src, verr := expandPath(p.RelationTo)
		if verr != nil {
			return nil, verr
		}
		if verr := d.checkLinkRead(cs, src); verr != nil {
			return nil, verr
		}
		rel, err := pathRelation(src, path)
		if err != nil {
			return nil, fileError("stat", src, err)
		}
		out["relation"] = rel
	}
	if p.Hold != nil {
		out["hold"] = d.holdOn(path, *p.Hold)
	}
	target := path
	if p.Part {
		fsys, verr := d.copyFS(access{cs: cs}, nil, path, p.PartID)
		if verr != nil {
			return nil, verr
		}
		defer fsys.Close()
		target = fsys.partName(path, p.PartID)
	}
	fi, err := os.Lstat(target)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			out["exists"] = false
			if p.Part {
				out["size"] = 0
			} else if d.missingReceiveFolder(cs, path) {
				out["receive"] = true
			}
			return out, nil
		}
		return nil, fileError("stat", path, err)
	}
	info := describe(target, fi)
	if info.Kind == "symlink" {
		out["link"] = []byte(info.Link)
	}
	out["exists"], out["info"], out["size"] = true, info, info.Size
	return out, nil
}

const fileStatNamesMax = 256

func (d *Daemon) fileStatNames(cs *connState, dir string, names []string) (any, *verbError) {
	if len(names) > fileStatNamesMax {
		return nil, newVerbError(ErrVerbInvalidParams, "names holds more than 256 names.")
	}
	infos := StatNames(dir, names, func(full string) bool { return d.checkLinkRead(cs, full) == nil })
	return map[string]any{"path": dir, "infos": infos}, nil
}

// StatNames describes names in the folder dir, as file-stat with names does.
// A name that is not there, is not one name, or that allow refuses is left
// out. Quick look calls it for a folder on this machine.
func StatNames(dir string, names []string, allow func(full string) bool) []FileInfo {
	infos := make([]FileInfo, 0, len(names))
	for _, name := range names {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
			continue
		}
		full := filepath.Join(dir, name)
		if allow != nil && !allow(full) {
			continue
		}
		fi, err := os.Lstat(full)
		if err != nil {
			continue
		}
		infos = append(infos, describe(full, fi))
	}
	return infos
}

func (d *Daemon) verbFileList(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Dir    string `json:"dir"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
		Hidden *bool  `json:"hidden"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	dir, verr := expandPath(p.Dir)
	if verr != nil {
		return nil, verr
	}
	if verr := d.checkLinkRead(cs, dir); verr != nil {
		return nil, verr
	}
	limit := p.Limit
	if limit <= 0 {
		limit = fileListDefault
	}
	limit = min(limit, fileListMax)
	showHidden := p.Hidden == nil || *p.Hidden

	f, err := os.Open(dir)
	if err != nil {
		return nil, fileError("list", dir, err)
	}
	defer func() { _ = f.Close() }()
	dirEntries, err := f.ReadDir(fileScanMax + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fileError("list", dir, err)
	}
	capped := len(dirEntries) > fileScanMax
	if capped {
		dirEntries = dirEntries[:fileScanMax]
	}
	type fileListCand struct {
		name    string
		dirLike bool
	}
	cands := make([]fileListCand, 0, len(dirEntries))
	viaLink := cs != nil && cs.viaLink
	homeDir, homeErr := os.UserHomeDir()
	var home, realDir string
	var lp linkPrivate
	if viaLink {
		if homeErr == nil {
			home = realPath(filepath.Clean(homeDir))
		}
		realDir = realPath(dir)
		lp = d.linkPrivateDirs()
	}
	denied := 0
	for _, de := range dirEntries {
		name := de.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if isPartName(name) {
			continue
		}
		mode := de.Type()
		isLink := mode&fs.ModeSymlink != 0
		if viaLink {
			var resolved string
			if isLink {
				resolved = realPath(filepath.Join(dir, name))
			} else {
				resolved = filepath.Join(realDir, name)
			}
			if linkReadDenied(resolved, home, lp) {
				denied++
				continue
			}
		}
		dirLike := mode.IsDir()
		if isLink {
			if ti, err := os.Stat(filepath.Join(dir, name)); err == nil {
				dirLike = ti.IsDir()
			}
		}
		cands = append(cands, fileListCand{name: name, dirLike: dirLike})
	}
	sort.Slice(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.dirLike != b.dirLike {
			return a.dirLike
		}
		return a.name != b.name && naturalLess(a.name, b.name)
	})
	total := len(cands)
	start := min(max(p.Offset, 0), total)
	end := min(start+limit, total)
	entries := make([]FileInfo, 0, end-start)
	for _, c := range cands[start:end] {
		full := filepath.Join(dir, c.name)
		fi, err := os.Lstat(full)
		if err != nil {
			continue
		}
		entries = append(entries, describe(full, fi))
	}
	out := map[string]any{
		"dir":     dir,
		"entries": entries,
		"total":   total,
		"capped":  capped,
	}
	if parent := filepath.Dir(dir); parent != dir {
		out["parent"] = parent
	}
	if end < total {
		out["next"] = end
	}
	if homeErr == nil {
		out["home"] = homeDir
	}
	if viaLink {
		out["access"] = d.linkAccessOf(cs, dir)
		out["denied"] = denied
	}
	return out, nil
}

func (f FileInfo) isDirLike() bool {
	return f.Kind == "dir" || (f.Kind == "symlink" && f.LinkKind == "dir")
}

func naturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] < utf8.RuneSelf && b[j] < utf8.RuneSelf {
			ca, cb := a[i], b[j]
			if ca >= '0' && ca <= '9' && cb >= '0' && cb <= '9' {
				si, sj := i, j
				for i < len(a) && a[i] >= '0' && a[i] <= '9' {
					i++
				}
				for j < len(b) && b[j] >= '0' && b[j] <= '9' {
					j++
				}
				if (i < len(a) && a[i] >= utf8.RuneSelf) || (j < len(b) && b[j] >= utf8.RuneSelf) {
					i, j = si, sj
				} else {
					for si < i && a[si] == '0' {
						si++
					}
					for sj < j && b[sj] == '0' {
						sj++
					}
					na, nb := a[si:i], b[sj:j]
					if len(na) != len(nb) {
						return len(na) < len(nb)
					}
					if na != nb {
						return na < nb
					}
					continue
				}
			} else {
				if ca >= 'A' && ca <= 'Z' {
					ca += 'a' - 'A'
				}
				if cb >= 'A' && cb <= 'Z' {
					cb += 'a' - 'A'
				}
				if ca != cb {
					return ca < cb
				}
				i++
				j++
				continue
			}
		}
		ca, wa := utf8.DecodeRuneInString(a[i:])
		cb, wb := utf8.DecodeRuneInString(b[j:])
		if unicode.IsDigit(ca) && unicode.IsDigit(cb) {
			si := i
			for i < len(a) {
				r, w := utf8.DecodeRuneInString(a[i:])
				if !unicode.IsDigit(r) {
					break
				}
				i += w
			}
			sj := j
			for j < len(b) {
				r, w := utf8.DecodeRuneInString(b[j:])
				if !unicode.IsDigit(r) {
					break
				}
				j += w
			}
			na := strings.TrimLeft(a[si:i], "0")
			nb := strings.TrimLeft(b[sj:j], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		la, lb := unicode.ToLower(ca), unicode.ToLower(cb)
		if la != lb {
			return la < lb
		}
		i += wa
		j += wb
	}
	ra, rb := utf8.RuneCountInString(a[i:]), utf8.RuneCountInString(b[j:])
	if ra != rb {
		return ra < rb
	}
	return a < b
}

func (d *Daemon) verbFileRead(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path   string `json:"path"`
		Offset int64  `json:"offset"`
		Length int64  `json:"length"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	length := p.Length
	if length <= 0 || length > fileReadMax {
		length = fileReadMax
	}
	f, fi, verr, err := d.openLinkRead(cs, path)
	if verr != nil {
		return nil, verr
	}
	if errors.Is(err, syscall.EISDIR) {
		return nil, invalidParam("path", echoName(path)+" is a folder: list it with file-list")
	}
	if err != nil {
		return nil, fileError("read", path, err)
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, max(p.Offset, 0))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fileError("read", path, err)
	}
	return map[string]any{
		"path":    path,
		"offset":  p.Offset,
		"size":    fi.Size(),
		"eof":     p.Offset+int64(n) >= fi.Size(),
		"content": base64.StdEncoding.EncodeToString(buf[:n]),
	}, nil
}

func (d *Daemon) prepareCopyDir(cs *connState, fsys fileFS, path, hold string) *verbError {
	if verr := d.heldAgainst(path, hold); verr != nil {
		return verr
	}
	return d.claimLinkDirs(cs, fsys, fsys.confineDir(path))
}

func (d *Daemon) verbFileMkdir(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path    string `json:"path"`
		Receive bool   `json:"receive"`
		Hold    string `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Receive {
		dir, verr := d.receiveFolder(cs)
		if verr != nil {
			return nil, verr
		}
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return map[string]any{"path": dir}, nil
		}
		p.Path = dir
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	if verr := d.checkLinkRead(cs, path); verr == nil {
		if fi, err := os.Stat(path); err == nil && fi.IsDir() {
			return map[string]any{"path": path}, nil
		}
	}
	fsys, verr := d.copyWriteFS(access{cs: cs}, nil, path)
	if verr != nil {
		return nil, verr
	}
	defer fsys.Close()
	if verr := d.prepareCopyDir(cs, fsys, path, p.Hold); verr != nil {
		return nil, verr
	}
	if err := fsys.MkdirAll(fsys.confineDir(path), 0o755); err != nil {
		return nil, fileError("make the folder", path, err)
	}
	return map[string]any{"path": path}, nil
}

func (d *Daemon) verbFileRename(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		From    string `json:"from"`
		To      string `json:"to"`
		Replace bool   `json:"replace"`
		Hold    string `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	from, verr := expandPath(p.From)
	if verr != nil {
		return nil, verr
	}
	to, verr := expandPath(p.To)
	if verr != nil {
		return nil, verr
	}
	if from == to {
		return map[string]any{"from": from, "to": to}, nil
	}
	if strings.HasPrefix(to+string(filepath.Separator), from+string(filepath.Separator)) {
		return nil, invalidParam("to", "a folder cannot move into itself")
	}
	if cs != nil && cs.viaLink && (isPartName(filepath.Base(from)) || isPartName(filepath.Base(to))) {
		return nil, newVerbError(ErrVerbForbidden, "move: "+echoName(filepath.Base(from))+" or "+echoName(filepath.Base(to))+" is a copy's part file, which a linked machine does not move")
	}
	fsys, verr := d.linkWriteFS(cs, from, to)
	if verr != nil {
		return nil, verr
	}
	defer fsys.Close()
	if !p.Replace {
		if _, err := fsys.Lstat(fsys.confine(to)); err == nil {
			return nil, newVerbError(ErrVerbFileExists, "move: "+echoName(to)+" already exists")
		}
	}
	if verr := d.heldMove(from, to, p.Hold); verr != nil {
		return nil, verr
	}
	if err := fsys.Rename(fsys.confine(from), fsys.confine(to)); err != nil {
		return nil, fileError("move", from, err)
	}
	return map[string]any{"from": from, "to": to}, nil
}

func (d *Daemon) verbFileRemove(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path      string `json:"path"`
		Recursive bool   `json:"recursive"`
		Hold      string `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	if home, err := os.UserHomeDir(); err == nil && (path == home || path == "/") {
		return nil, invalidParam("path", "tuios does not remove "+echoName(path))
	}
	fsys, verr := d.linkWriteFS(cs, path)
	if verr != nil {
		return nil, verr
	}
	defer fsys.Close()
	if verr := d.heldAgainst(path, p.Hold); verr != nil {
		return nil, verr
	}
	var err error
	if p.Recursive {
		err = fsys.RemoveAll(fsys.confine(path))
	} else {
		err = fsys.Remove(fsys.confine(path))
	}
	if err != nil {
		return nil, fileError("remove", path, err)
	}
	return map[string]any{"path": path}, nil
}

func hashRange(ctx context.Context, path string, offset, length int64) (string, int64, error) {
	return hashRangeIn(ctx, fileFS{}, path, offset, length)
}

func hashRangeIn(ctx context.Context, fsys fileFS, path string, offset, length int64) (string, int64, error) {
	f, _, err := openRegularIn(fsys, path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	return hashOpen(ctx, f, offset, length)
}

var hashBuffers = sync.Pool{New: func() any { return new([1 << 20]byte) }}

func hashOpen(ctx context.Context, f *os.File, offset, length int64) (string, int64, error) {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return "", 0, err
	}
	h := sha256.New()
	var r io.Reader = ctxReader{ctx: ctx, r: f}
	if length >= 0 {
		r = io.LimitReader(r, length)
	}
	buf := hashBuffers.Get().(*[1 << 20]byte)
	defer hashBuffers.Put(buf)
	n, err := io.CopyBuffer(h, r, buf[:])
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func (d *Daemon) verbFileHash(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		CopyRoot string `json:"copy_root"`
		Path     string `json:"path"`
		Offset   int64  `json:"offset"`
		Length   *int64 `json:"length"`
		Part     bool   `json:"part"`
		PartID   string `json:"part_id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := checkPartID(p.PartID); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	length := int64(-1)
	if p.Length != nil {
		length = *p.Length
	}
	var f *os.File
	var err error
	if p.Part {
		if verr := d.checkLinkRead(cs, path); verr != nil {
			return nil, verr
		}
		fsys, verr := d.copyFS(access{cs: cs}, nil, path, p.PartID)
		if verr != nil {
			return nil, verr
		}
		defer fsys.Close()
		f, _, err = openRegularIn(fsys, fsys.partName(path, p.PartID))
	} else {
		f, _, verr, err = d.openCopySource(cs, path, p.CopyRoot)
		if verr != nil {
			return nil, verr
		}
	}
	if err != nil {
		return nil, fileError("hash", path, err)
	}
	defer func() { _ = f.Close() }()
	sum, n, err := hashOpen(d.ctx, f, max(p.Offset, 0), length)
	if err != nil {
		return nil, fileError("hash", path, err)
	}
	return map[string]any{"path": path, "sha256": sum, "bytes": n}, nil
}

func (d *Daemon) verbOpenFileStream(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		CopyRoot  string          `json:"copy_root"`
		Confirmed string          `json:"confirmed"`
		Path      string          `json:"path"`
		Mode      string          `json:"mode"`
		Offset    int64           `json:"offset"`
		Length    int64           `json:"length"`
		PartID    string          `json:"part_id"`
		Compress  json.RawMessage `json:"compress"`
		Sum       bool            `json:"sum"`
		Progress  bool            `json:"progress"`
		Hold      string          `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := checkPartID(p.PartID); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	if p.Offset < 0 || p.Length < 0 {
		return nil, invalidParam("offset", "offset and length cannot be negative")
	}
	compress := ""
	switch c := strings.TrimSpace(string(p.Compress)); c {
	case "", "false", "null":
	case "true":
		compress = "on"
	case `"auto"`:
		compress = "auto"
	default:
		return nil, invalidParam("compress", "compress is true, false or \"auto\"")
	}
	switch p.Mode {
	case "read", "":
		f, fi, verr, err := d.openCopySource(cs, path, p.CopyRoot)
		if verr != nil {
			return nil, verr
		}
		if err != nil {
			return nil, fileError("read", path, err)
		}
		size := fi.Size()
		if p.Offset > size {
			_ = f.Close()
			return nil, invalidParam("offset", "offset is past the end of the file")
		}
		send := size - p.Offset
		if p.Length > 0 {
			send = min(send, p.Length)
		}
		z := compress == "on" || compress == "auto" && compressibleFile(f, path, send, p.Offset)
		if _, err := f.Seek(p.Offset, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, fileError("read", path, err)
		}
		cs.abandon = func() { _ = f.Close() }
		cs.takeover = func(_ *bufio.Reader) {
			defer func() { _ = f.Close() }()
			_ = cs.conn.SetWriteDeadline(time.Time{})
			h := sha256.New()
			body := io.TeeReader(io.LimitReader(f, send), h)
			bw := bufio.NewWriterSize(cs.conn, 256<<10)
			var n int64
			var err error
			if z {
				fw := getFlateWriter(bw)
				n, err = io.CopyBuffer(fw, body, make([]byte, 256<<10))
				if err == nil {
					err = fw.Close()
				}
				putFlateWriter(fw)
			} else {
				n, err = io.CopyBuffer(bw, body, make([]byte, 256<<10))
			}
			if err == nil && p.Sum {
				t := map[string]any{"sha256": hex.EncodeToString(h.Sum(nil))}
				if now, serr := f.Stat(); n < send || serr != nil || now.Size() != size || !now.ModTime().Equal(fi.ModTime()) {
					t = map[string]any{"error": echoName(path) + " changed while it was copied. Copy it again when it is not being written."}
				}
				line, _ := jsonx.Marshal(t)
				_, _ = bw.Write(append(line, '\n'))
			}
			_ = bw.Flush()
			_ = cs.conn.Close()
		}
		out := map[string]any{"path": path, "mode": "read", "size": size, "offset": p.Offset, "mtime": fi.ModTime().UnixMilli()}
		if p.Length > 0 {
			out["length"] = send
		}
		if z {
			out["compressed"] = true
		}
		if p.Sum {
			out["sum"] = true
		}
		return out, nil
	case "write", "range":
		ranged := p.Mode == "range"
		if compress == "auto" {
			return nil, invalidParam("compress", "a write says whether its bytes are compressed: true or false")
		}
		fsys, verr := d.preparePart(access{cs: cs}, nil, path, p.PartID, p.Confirmed)
		if verr != nil {
			return nil, verr
		}
		defer fsys.Close()
		if verr := d.heldAgainst(path, p.Hold); verr != nil {
			return nil, verr
		}
		dir := filepath.Dir(path)
		if verr := d.openCopyFolder(cs, fsys, dir, p.Hold); verr != nil {
			return nil, verr
		}
		confined := fsys.partName(path, p.PartID)
		claimAt := p.Offset
		if ranged {
			claimAt = 0
		}
		release, verr := d.claimLinkWrite(cs, fsys.confine(path), confined, claimAt, p.Length)
		if verr != nil {
			return nil, verr
		}
		f, err := openPart(fsys, confined)
		if err != nil {
			release()
			return nil, fileError("write", path, err)
		}
		d.transfers.parts.note(filepath.Dir(confined))
		fi, err := f.Stat()
		if err != nil {
			release()
			_ = f.Close()
			return nil, fileError("write", path, err)
		}
		if !ranged && p.Offset > fi.Size() {
			release()
			_ = f.Close()
			return nil, invalidParam("offset", "offset "+strconv.FormatInt(p.Offset, 10)+" is past the part's "+strconv.FormatInt(fi.Size(), 10)+" bytes")
		}
		if !ranged {
			if err := f.Truncate(p.Offset); err != nil {
				release()
				_ = f.Close()
				return nil, fileError("write", path, err)
			}
		}
		if _, err := f.Seek(p.Offset, io.SeekStart); err != nil {
			release()
			_ = f.Close()
			return nil, fileError("write", path, err)
		}
		cs.abandon = func() {
			release()
			_ = f.Close()
		}
		cs.takeover = func(br *bufio.Reader) {
			defer release()
			defer func() { _ = f.Close() }()
			_ = cs.conn.SetReadDeadline(time.Time{})
			var src io.Reader = br
			var fr io.ReadCloser
			if compress == "on" {
				fr = getFlateReader(br)
				src = fr
			}
			h := sha256.New()
			var dst io.Writer = f
			whole := !ranged && p.Offset == 0
			if whole {
				dst = io.MultiWriter(f, h)
			}
			var tell *writeProgress
			if p.Progress {
				tell = startWriteProgress(cs.conn)
				dst = &landedWriter{w: dst, n: &tell.written}
			}
			n, cerr := io.CopyBuffer(dst, io.LimitReader(src, p.Length), make([]byte, 256<<10))
			tell.stop()
			if fr != nil {
				if cerr == nil && n == p.Length {
					cerr = flateEnd(fr)
				}
				putFlateReader(fr)
			}
			syncErr := syncData(f)
			reply := map[string]any{"part_size": p.Offset + n, "written": n}
			switch {
			case cerr != nil:
				ve := fileError("write", path, cerr)
				reply["error"], reply["code"] = ve.Message, ve.Code
			case syncErr != nil:
				ve := fileError("write", path, syncErr)
				reply["error"], reply["code"] = ve.Message, ve.Code
			case n < p.Length:
				reply["error"] = "the sender stopped after " + strconv.FormatInt(n, 10) + " of " + strconv.FormatInt(p.Length, 10) + " bytes"
			default:
				if whole {
					d.transfers.sums.put(confined, f, hex.EncodeToString(h.Sum(nil)))
				}
			}
			line, _ := jsonx.Marshal(reply)
			_ = cs.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			_, _ = cs.conn.Write(append(line, '\n'))
			_ = cs.conn.Close()
		}
		return map[string]any{"path": path, "mode": p.Mode, "part_size": fi.Size(), "offset": p.Offset}, nil
	default:
		return nil, invalidParam("mode", "mode is read, write or range", "read", "write", "range")
	}
}

const writeProgressEvery = 250 * time.Millisecond

type writeProgress struct {
	written atomic.Int64
	done    chan struct{}
	ended   chan struct{}
}

func startWriteProgress(conn net.Conn) *writeProgress {
	p := &writeProgress{done: make(chan struct{}), ended: make(chan struct{})}
	go func() {
		defer close(p.ended)
		t := time.NewTicker(writeProgressEvery)
		defer t.Stop()
		var told int64
		for {
			select {
			case <-p.done:
				return
			case <-t.C:
			}
			n := p.written.Load()
			if n == told {
				continue
			}
			line, _ := jsonx.Marshal(map[string]any{"written": n})
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := conn.Write(append(line, '\n')); err != nil {
				return
			}
			told = n
		}
	}()
	return p
}

type landedWriter struct {
	w io.Writer
	n *atomic.Int64
}

func (l *landedWriter) Write(b []byte) (int, error) {
	n, err := l.w.Write(b)
	l.n.Add(int64(n))
	return n, err
}

func (p *writeProgress) stop() {
	if p == nil {
		return
	}
	close(p.done)
	<-p.ended
}

type commitOpts struct {
	known     string
	label     string
	noDirSync bool
	held      func(string) *verbError
}

func commitPart(ctx context.Context, fsys fileFS, path, partID, want, conflict string, perm uint32, mtime int64, o commitOpts) (final, sum string, skipped bool, verr *verbError) {
	part := fsys.partName(path, partID)
	if fi, err := fsys.Lstat(part); err != nil {
		return "", "", false, fileError("check", part, err)
	} else if !fi.Mode().IsRegular() {
		return "", "", false, fileError("check", part, &fs.PathError{Op: "check", Path: part, Err: errNotRegular})
	}
	if pf, err := fsys.OpenFile(part, os.O_RDONLY|oNoFollow|oNonBlock, 0); err == nil {
		n, lerr := fileLinks(pf)
		_ = pf.Close()
		if lerr != nil || n > 1 {
			return "", "", false, fileError("check", part, &fs.PathError{Op: "check", Path: part, Err: errHardLinked})
		}
	}
	got := o.known
	if got == "" {
		var err error
		got, _, err = hashRangeIn(ctx, fsys, part, 0, -1)
		if err != nil {
			return "", "", false, fileError("check", part, err)
		}
	}
	if want != "" && !strings.EqualFold(got, want) {
		_ = fsys.Remove(part)
		return "", got, false, newVerbError(ErrVerbHashMismatch, "the copy of "+echoName(filepath.Base(path))+" does not match the original, so it was removed")
	}
	final = path
	if fi, err := fsys.Lstat(path); err == nil {
		if fi.IsDir() {
			_ = fsys.Remove(part)
			return "", got, false, newVerbError(ErrVerbFileExists, echoName(path)+" is a folder, so a file cannot go there")
		}
		switch conflict {
		case "replace":
		case "keep-both":
			final = freeNameIn(fsys, path, o.label)
		case "skip":
			_ = fsys.Remove(part)
			return path, got, true, nil
		default:
			_ = fsys.Remove(part)
			return "", got, false, newVerbError(ErrVerbFileExists, echoName(path)+" already exists")
		}
	}
	if perm != 0 {
		_ = fsys.Chmod(part, fsys.commitMode(perm))
	}
	if mtime > 0 {
		t := time.UnixMilli(mtime)
		_ = fsys.Chtimes(part, t, t)
	}
	for {
		if o.held != nil {
			if verr := o.held(final); verr != nil {
				_ = fsys.Remove(part)
				return "", got, false, verr
			}
		}
		err := fsys.publishPart(part, final, conflict == "replace")
		if err == nil {
			break
		}
		if errors.Is(err, fs.ErrExist) {
			switch conflict {
			case "keep-both":
				next := freeNameIn(fsys, path, o.label)
				if next != final {
					final = next
					continue
				}
			case "skip":
				_ = fsys.Remove(part)
				return path, got, true, nil
			}
			_ = fsys.Remove(part)
		}
		return "", got, false, fileError("finish", final, err)
	}
	if !o.noDirSync {
		syncDir(fsys, filepath.Dir(final))
	}
	return final, got, false, nil
}

func syncDir(fsys fileFS, dir string) {
	if f, err := fsys.OpenFile(dir, os.O_RDONLY, 0); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
}

const keepLabelMax = 64

func checkKeepLabel(label string) *verbError {
	if len(label) > keepLabelMax {
		return invalidParam("label", "a label is at most 64 bytes")
	}
	for _, r := range label {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return invalidParam("label", "a label cannot hold a slash or a control character")
		}
	}
	return nil
}

func freeNameIn(fsys fileFS, path, label string) string {
	dir, base := filepath.Split(path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if ext == base {
		stem, ext = base, ""
	}
	free := func(cand string) bool {
		_, err := fsys.Lstat(cand)
		return err != nil
	}
	if label != "" {
		stem += " (" + label + ")"
		if cand := filepath.Join(dir, stem+ext); free(cand) {
			return cand
		}
	}
	for i := 2; ; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s %d%s", stem, i, ext))
		if free(cand) {
			return cand
		}
	}
}

func (d *Daemon) verbFileCommit(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Confirmed string `json:"confirmed"`
		Path      string `json:"path"`
		SHA256    string `json:"sha256"`
		Conflict  string `json:"conflict"`
		Perm      uint32 `json:"perm"`
		MTime     int64  `json:"mtime"`
		PartID    string `json:"part_id"`
		Label     string `json:"label"`
		Hold      string `json:"hold"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := checkPartID(p.PartID); verr != nil {
		return nil, verr
	}
	if verr := checkKeepLabel(p.Label); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	switch p.Conflict {
	case "", "fail", "replace", "keep-both", "skip":
	default:
		return nil, invalidParam("conflict", "conflict is replace, keep-both, skip or fail", "replace", "keep-both", "skip", "fail")
	}
	fsys, verr := d.preparePart(access{cs: cs}, nil, path, p.PartID, p.Confirmed)
	if verr != nil {
		return nil, verr
	}
	defer fsys.Close()
	target := fsys.confine(path)
	known := d.transfers.sums.take(fsys, fsys.partName(target, p.PartID))
	final, sum, skipped, verr := commitPart(d.ctx, fsys, target, p.PartID, p.SHA256, p.Conflict, p.Perm, p.MTime, commitOpts{known: known, label: p.Label, held: d.heldCheck(path, p.Hold)})
	if _, err := os.Lstat(fsys.partName(target, p.PartID)); err != nil {
		d.linkFiles.partDone(cs, fsys.partName(target, p.PartID))
	}
	if verr != nil {
		return nil, verr
	}
	out := map[string]any{"path": final, "sha256": sum}
	if skipped {
		out["skipped"] = true
	}
	return out, nil
}

func (d *Daemon) verbFileAbort(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path   string `json:"path"`
		PartID string `json:"part_id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := checkPartID(p.PartID); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	fsys, verr := d.copyFS(access{cs: cs}, nil, path, p.PartID)
	if verr != nil {
		return nil, verr
	}
	defer fsys.Close()
	part := fsys.partName(path, p.PartID)
	err := fsys.discardPart(fsys.confine(part))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fileError("remove the part of", path, err)
	}
	d.linkFiles.partDone(cs, fsys.confine(part))
	return map[string]any{"path": path}, nil
}

const fileWalkMax = 1_000_000

// FileWalkReplyMax bounds the entries of a walk answered in one JSON reply,
// which a reader takes as one line.
const FileWalkReplyMax = 20000

const fileWalkSkippedMax = 200

// WalkEntry is one file of a folder being copied, relative to the folder.
type WalkEntry struct {
	Rel  string `json:"rel"`
	Size int64  `json:"size"`
	Dir  bool   `json:"dir,omitempty"`
	Perm uint32 `json:"perm,omitempty"`
	// MTime is the file's modification time in Unix ms, for the copy to
	// keep.
	MTime int64  `json:"mtime,omitempty"`
	Link  []byte `json:"link,omitempty"`
}

// SkippedItem is something in a folder that a copy does not carry: a link,
// a named pipe, a socket or a device.
type SkippedItem struct {
	Rel  string `json:"rel"`
	Kind string `json:"kind"`
}

type walkResult struct {
	entries      []WalkEntry
	total        int64
	skipped      []SkippedItem
	skippedCount int
	denied       int
}

func skippedKind(m fs.FileMode) string {
	switch {
	case m&fs.ModeSymlink != 0:
		return "symlink"
	case m&fs.ModeNamedPipe != 0:
		return "pipe"
	case m&fs.ModeSocket != 0:
		return "socket"
	case m&fs.ModeDevice != 0:
		return "device"
	}
	return "other"
}

func walkTree(root string, limit int, links bool, denied func(string) bool) (walkResult, error) {
	var out walkResult
	err := walkTreeTo(root, limit, links, countDenied(denied, &out.denied), func(e WalkEntry) error {
		out.entries = append(out.entries, e)
		out.total += e.Size
		return nil
	}, func(s SkippedItem) {
		out.skippedCount++
		if len(out.skipped) < fileWalkSkippedMax {
			out.skipped = append(out.skipped, s)
		}
	})
	return out, err
}

func countDenied(denied func(string) bool, n *int) func(string) bool {
	if denied == nil {
		return nil
	}
	return func(p string) bool {
		if denied(p) {
			*n++
			return true
		}
		return false
	}
}

func walkTreeTo(root string, limit int, links bool, denied func(string) bool, emit func(WalkEntry) error, skip func(SkippedItem)) error {
	n := 0
	dir, err := openRealDir(root, false)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return fs.WalkDir(dir.FS(), ".", func(rel string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if denied != nil && denied(filepath.Join(root, filepath.FromSlash(rel))) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if n >= limit {
			return errWalkTooLarge(limit)
		}
		switch {
		case de.IsDir():
			n++
			return emit(WalkEntry{Rel: rel, Dir: true})
		case links && de.Type()&fs.ModeSymlink != 0:
			if isPartName(de.Name()) {
				return nil
			}
			target, err := dir.Readlink(filepath.FromSlash(rel))
			if err != nil {
				return err
			}
			n++
			return emit(WalkEntry{Rel: rel, Link: []byte(target)})
		case de.Type().IsRegular():
			if isPartName(de.Name()) {
				return nil
			}
			fi, err := de.Info()
			if err != nil {
				return err
			}
			n++
			return emit(WalkEntry{Rel: rel, Size: fi.Size(), Perm: uint32(fi.Mode().Perm()), MTime: fi.ModTime().UnixMilli()})
		default:
			skip(SkippedItem{Rel: rel, Kind: skippedKind(de.Type())})
		}
		return nil
	})
}

type walkTooLarge struct{ limit int }

func (e walkTooLarge) Error() string {
	return "the folder holds more than " + strconv.Itoa(e.limit) + " files and folders"
}

func errWalkTooLarge(limit int) error { return walkTooLarge{limit} }

func isWalkTooLarge(err error) bool {
	var w walkTooLarge
	return errors.As(err, &w)
}

func (d *Daemon) verbFileWalk(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path   string `json:"path"`
		Stream bool   `json:"stream"`
		Links  bool   `json:"links"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	path, verr := expandPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	root, verr := d.accWalkRoot(access{cs: cs}, path)
	if verr != nil {
		return nil, verr
	}
	if p.Stream {
		fi, err := os.Stat(root)
		if err != nil {
			return nil, fileError("list", path, err)
		}
		if !fi.IsDir() {
			return nil, invalidParam("path", echoName(path)+" is not a folder")
		}
		cs.takeover = func(_ *bufio.Reader) {
			_ = cs.conn.SetWriteDeadline(time.Time{})
			bw := bufio.NewWriterSize(cs.conn, 64<<10)
			enc := json.NewEncoder(bw)
			var total int64
			var skipped []SkippedItem
			count, denied := 0, 0
			err := walkTreeTo(root, fileWalkMax, p.Links, countDenied(d.linkWalkDenied(cs), &denied), func(e WalkEntry) error {
				total += e.Size
				return enc.Encode(e)
			}, func(s SkippedItem) {
				count++
				if len(skipped) < fileWalkSkippedMax {
					skipped = append(skipped, s)
				}
			})
			end := map[string]any{"end": true, "bytes": total, "skipped": skipped, "skipped_count": count, "denied": denied}
			if err != nil {
				v := fileError("list", path, err)
				if isWalkTooLarge(err) {
					v = newVerbError(ErrVerbInvalidParams, "copy: "+err.Error())
				}
				end = map[string]any{"end": true, "code": v.Code, "error": v.Message}
			}
			_ = enc.Encode(end)
			_ = bw.Flush()
			_ = cs.conn.Close()
		}
		return map[string]any{"path": path, "stream": true}, nil
	}
	w, err := walkTree(root, FileWalkReplyMax, p.Links, d.linkWalkDenied(cs))
	if isWalkTooLarge(err) {
		return nil, newVerbError(ErrVerbInvalidParams, "copy: "+err.Error()+". Ask with stream for a larger folder")
	}
	if err != nil {
		return nil, fileError("list", path, err)
	}
	skipped := w.skipped
	if skipped == nil {
		skipped = []SkippedItem{}
	}
	return map[string]any{"path": path, "entries": w.entries, "bytes": w.total, "skipped": skipped, "skipped_count": w.skippedCount, "denied": w.denied}, nil
}

func fileVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "file-stat", scope: scopeDeny, link: needList, handler: (*Daemon).verbFileStat},
		{name: "file-list", scope: scopeDeny, link: needList, handler: (*Daemon).verbFileList},
		{name: "file-read", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileRead},
		{name: "file-mkdir", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileMkdir},
		{name: "file-rename", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileRename},
		{name: "file-trash", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileTrash},
		{name: "file-untrash", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileUntrash},
		{name: "file-remove", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileRemove},
		{name: "file-hash", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileHash},
		{name: "file-walk", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileWalk},
		{name: "file-find", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileFind},
		{name: "open-file-stream", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbOpenFileStream},
		{name: "file-commit", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileCommit},
		{name: "file-abort", scope: scopeDeny, link: needFiles, handler: (*Daemon).verbFileAbort},
	})
}
