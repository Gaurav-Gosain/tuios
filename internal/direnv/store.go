package direnv

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/tape/trust"
)

// Entry is one approved file: its path, the SHA-256 of the bytes the
// person saw, and those bytes.
type Entry struct {
	Path       string    `json:"path"`
	SHA256     string    `json:"sha256"`
	Content    string    `json:"content"`
	ApprovedAt time.Time `json:"approved_at"`
}

// Store holds the approvals in one 0600 JSON file in the state folder. It
// reads the file again when it changed on disk. A file that others can
// read or write, or that the person does not own, is not used, so a planted
// approval is never honoured.
type Store struct {
	path string

	mu      sync.Mutex
	entries map[string]Entry
	stamp   time.Time
	size    int64
	warning string
}

// DefaultPath is the approvals file in the tuios state folder.
func DefaultPath() string {
	return filepath.Join(xdg.StateHome, "tuios", "env-approvals.json")
}

// Open returns the store at path. Nothing is read until it is used.
func Open(path string) *Store { return &Store{path: path} }

// Warning says why the approvals file on disk was not used, or is empty.
func (s *Store) Warning() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.warning
}

func (s *Store) loadLocked() {
	info, err := os.Lstat(s.path)
	if err != nil {
		s.entries, s.stamp, s.size, s.warning = map[string]Entry{}, time.Time{}, 0, ""
		return
	}
	if s.entries != nil && info.ModTime().Equal(s.stamp) && info.Size() == s.size {
		return
	}
	s.entries, s.stamp, s.size, s.warning = map[string]Entry{}, info.ModTime(), info.Size(), ""
	if why, ok := trust.Hygiene(info); !ok || info.Mode().Perm()&0o077 != 0 {
		if ok {
			why = "readable by others"
		}
		s.warning = "the approvals file " + s.path + " is " + why + ". tuios does not use it"
		return
	}
	fd, err := openNoFollow(s.path)
	if err != nil {
		s.warning = "the approvals file " + s.path + " cannot be read"
		return
	}
	defer func() { _ = fd.Close() }()
	data, err := io.ReadAll(io.LimitReader(fd, 64<<20))
	if err != nil {
		s.warning = "the approvals file " + s.path + " cannot be read"
		return
	}
	var list []Entry
	if err := jsonx.Unmarshal(data, &list); err != nil {
		s.warning = "the approvals file " + s.path + " is damaged. tuios does not use it"
		return
	}
	for _, e := range list {
		if e.Path != "" && e.SHA256 != "" {
			s.entries[e.Path] = e
		}
	}
}

func (s *Store) saveLocked() error {
	list := s.listLocked()
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return errfmt.Errorf("creating the state folder: %w", err)
	}
	if err := atomicfile.WritePrivate(s.path, data, false); err != nil {
		return errfmt.Errorf("writing the approvals file: %w", err)
	}
	if info, err := os.Lstat(s.path); err == nil {
		s.stamp, s.size = info.ModTime(), info.Size()
	}
	return nil
}

func (s *Store) listLocked() []Entry {
	list := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		list = append(list, e)
	}
	sortx.SortFunc(list, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return list
}

// Approved reports whether f is approved: the store holds its path with
// the same hash and the same bytes.
func (s *Store) Approved(f File) bool {
	if f.Reason != "" || f.Hash == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.warning != "" {
		return false
	}
	e, ok := s.entries[f.Path]
	return ok && e.SHA256 == f.Hash && e.Content == string(f.Content)
}

// Approve records f. The caller passes the File it showed the person, so
// the bytes approved are the bytes they saw.
func (s *Store) Approve(f File) error {
	if f.Reason != "" || f.Hash == "" {
		return errfmt.Errorf("%s cannot be approved: %s", f.Path, f.Reason)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.warning != "" {
		s.entries = map[string]Entry{}
	}
	s.entries[f.Path] = Entry{Path: f.Path, SHA256: f.Hash, Content: string(f.Content), ApprovedAt: time.Now().UTC()}
	return s.saveLocked()
}

// Revoke removes the approval of path. removed is false when there was
// none.
func (s *Store) Revoke(path string) (removed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if _, ok := s.entries[path]; !ok {
		return false, nil
	}
	delete(s.entries, path)
	return true, s.saveLocked()
}

// List returns every approval, by path.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.listLocked()
}

// Result is what a new shell in a folder gets.
type Result struct {
	// Env is NAME=value for each variable, nearest file last, so a later
	// entry wins.
	Env []string
	// Waiting are files that could be used but are not approved: new or
	// changed since the approval.
	Waiting []File
}

// Resolve reads every file from dir up to home and returns the variables
// of the approved ones. A nearer file wins over a farther one.
func (s *Store) Resolve(dir, home string, lookup func(string) (string, bool)) Result {
	var res Result
	paths := Find(dir, home)
	if len(paths) == 0 {
		return res
	}
	set := map[string]int{}
	for _i := len(paths) - 1; _i >= 0; _i-- {
		p := paths[_i]
		f := Read(p)
		if f.Reason != "" {
			continue
		}
		if !s.Approved(f) {
			res.Waiting = append(res.Waiting, f)
			continue
		}
		vars, _ := Parse(f.Content, lookup)
		for _, v := range vars {
			kv := v.Name + "=" + v.Value
			if at, ok := set[v.Name]; ok {
				res.Env[at] = kv
				continue
			}
			set[v.Name] = len(res.Env)
			res.Env = append(res.Env, kv)
		}
	}
	return res
}
