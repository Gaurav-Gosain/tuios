package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const maxEntries = 5000

func hostPath(p, base string) string {
	p = strings.TrimSpace(p)
	switch {
	case p == "" || p == "~":
		return proto.Home()
	case strings.HasPrefix(p, "~/") || runtime.GOOS == "windows" && strings.HasPrefix(p, `~\`):
		return filepath.Join(proto.Home(), p[2:])
	case filepath.IsAbs(p):
		return filepath.Clean(p)
	}
	if base == "" {
		base = proto.Home()
	}
	return filepath.Join(hostPath(base, ""), p)
}

func fsList(p proto.FSListParams) (proto.FSList, error) {
	dir := hostPath(p.Dir, "")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return proto.FSList{}, err
	}
	out := proto.FSList{Dir: dir, Home: proto.Home(), Entries: []proto.FSEntry{}}
	if parent := filepath.Dir(dir); parent != dir {
		out.Parent = parent
	}
	repos := 0
	for _, e := range entries {
		name := e.Name()
		if !p.Hidden && strings.HasPrefix(name, ".") {
			continue
		}
		fe := proto.FSEntry{Name: name, Dir: e.IsDir()}
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(dir, name)); err == nil {
				fe.Dir = st.IsDir()
			}
		}
		if fe.Dir && repos < 500 {
			repos++
			if _, err := os.Stat(filepath.Join(dir, name, ".git")); err == nil {
				fe.Repo = true
			}
		}
		out.Entries = append(out.Entries, fe)
		if len(out.Entries) >= maxEntries {
			break
		}
	}
	if p.Ignored {
		names := make([]string, len(out.Entries))
		for i, e := range out.Entries {
			names[i] = e.Name
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		ignored := git.Ignored(ctx, dir, names)
		cancel()
		for i := range out.Entries {
			out.Entries[i].Ignored = ignored[out.Entries[i].Name]
		}
	}
	slices.SortFunc(out.Entries, func(a, b proto.FSEntry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

func fsStat(p proto.FSStatParams) proto.FSStat {
	path := hostPath(p.Path, p.Base)
	st, err := os.Stat(path)
	if err != nil {
		return proto.FSStat{Path: path}
	}
	return proto.FSStat{Path: path, Exists: true, Dir: st.IsDir(), Size: st.Size()}
}

const maxRead = 32 << 20

func fsRead(p proto.FSReadParams) (proto.FSRead, error) {
	limit := p.Max
	if limit <= 0 || limit > maxRead {
		limit = maxRead
	}
	f, err := os.Open(hostPath(p.Path, ""))
	if err != nil {
		return proto.FSRead{}, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.IsDir() {
		return proto.FSRead{}, errfmt.Errorf("%s is no file", p.Path)
	} else if st.Size() > limit {
		return proto.FSRead{}, errfmt.Errorf("%s is larger than %d bytes", p.Path, limit)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit))
	return proto.FSRead{Data: b}, err
}

func fsWrite(p proto.FSWriteParams) (string, error) {
	path := hostPath(p.Path, "")
	hash := p.Hash
	if p.Force {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		hash = git.Hash(b)
	}
	if err := git.WriteFile(path, hash, p.Text); err != nil {
		return "", err
	}
	pokeAt(path)
	return git.Hash([]byte(p.Text)), nil
}

func pokeAt(string) {}

func changeable(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", errfmt.Errorf("%s is not an absolute path", p)
	}
	p = filepath.Clean(p)
	if filepath.Dir(p) == p || p == filepath.Clean(proto.Home()) {
		return "", errfmt.Errorf("%s can't change", p)
	}
	return p, nil
}

func fsCreate(p proto.FSCreateParams) error {
	path, err := changeable(p.Path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // folders in the person's own tree, as mkdir makes them
		return err
	}
	if p.Dir {
		err = os.Mkdir(path, 0o755) //nolint:gosec // a folder the person makes in their own tree, as mkdir makes it
	} else {
		var f *os.File
		if f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil { //nolint:gosec // a file the person makes in their own folder, as touch makes it
			err = f.Close()
		}
	}
	if errors.Is(err, os.ErrExist) {
		return errfmt.Errorf("%s is there already", filepath.Base(path))
	}
	if err == nil {
		pokeAt(path)
	}
	return err
}

func fsRename(p proto.FSRenameParams) error {
	from, err := changeable(p.From)
	if err != nil {
		return err
	}
	to, err := changeable(p.To)
	if err != nil {
		return err
	}
	if st, err := os.Lstat(to); err == nil {
		if fst, ferr := os.Lstat(from); ferr != nil || !os.SameFile(st, fst) {
			return errfmt.Errorf("%s is there already", filepath.Base(to))
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil { //nolint:gosec // folders in the person's own tree, as mkdir makes them
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	pokeAt(from)
	pokeAt(to)
	return nil
}

func fsDelete(p proto.FSDeleteParams) error {
	path, err := changeable(p.Path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	pokeAt(path)
	return nil
}

const maxPaste = 32 << 20

func pasteDir() (string, error) {
	base := filepath.Join(os.TempDir(), "kero")
	if uid := os.Getuid(); uid >= 0 {
		base = filepath.Join(os.TempDir(), fmt.Sprintf("kero-%d", uid))
	}
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
		if st, err := os.Stat(rt); err == nil && st.IsDir() {
			base = filepath.Join(rt, "kero")
		}
	}
	dir := filepath.Join(base, "paste")
	for _, d := range []string{base, dir} {
		if err := privateDir(d); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func privateDir(dir string) error {
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		st, err = os.Lstat(dir)
	}
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || !ownedByUser(st) {
		return errors.New("the directory for pasted files is not yours alone: " + dir)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return os.Chmod(dir, 0o700) //nolint:gosec // a directory: 0700 is the owner alone
	}
	return nil
}

func pasteFile(p proto.PasteFileParams) (proto.PasteFile, error) {
	if len(p.Data) > maxPaste {
		return proto.PasteFile{}, errfmt.Errorf("a pasted file is at most %d MB", maxPaste>>20)
	}
	name := path.Base(path.Clean("/" + strings.ReplaceAll(p.Name, `\`, "/")))
	if name == "/" {
		name = "pasted"
	}
	name = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	dir, err := pasteDir()
	if err != nil {
		return proto.PasteFile{}, err
	}
	now := time.Now()
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > 7*24*time.Hour {
				os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
	sub, err := os.MkdirTemp(dir, now.Format("20060102-150405-"))
	if err != nil {
		return proto.PasteFile{}, err
	}
	path := filepath.Join(sub, name)
	if err := os.WriteFile(path, p.Data, 0o600); err != nil {
		return proto.PasteFile{}, err
	}
	return proto.PasteFile{Path: path}, nil
}
