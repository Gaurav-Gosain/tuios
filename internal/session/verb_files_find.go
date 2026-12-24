package session

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	fileFindDefault = 200
	fileFindMax     = 1000
	fileFindScanMax = 200000
	fileFindBudget  = 2 * time.Second
	fileFindGitMax  = 4 << 20
)

// FoundFile is one file that file-find names.
type FoundFile struct {
	FileInfo
	// Rel is the path under the folder of the search, slash separated.
	Rel string `json:"rel"`
	// Git is what git says of a changed file: modified, added, deleted,
	// renamed or untracked.
	Git string `json:"git,omitempty"`
}

var fileFindSkip = map[string]bool{".git": true, "node_modules": true, ".hg": true, ".svn": true, "__pycache__": true}

var errFindStop = errors.New("stop")

func (d *Daemon) verbFileFind(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Dir    string `json:"dir"`
		Query  string `json:"query"`
		What   string `json:"what"`
		Limit  int    `json:"limit"`
		Hidden bool   `json:"hidden"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	dir, verr := expandPath(p.Dir)
	if verr != nil {
		return nil, verr
	}
	root, verr := d.linkWalkRoot(cs, dir)
	if verr != nil {
		return nil, verr
	}
	if fi, err := os.Stat(root); err != nil {
		return nil, fileError("find", dir, err)
	} else if !fi.IsDir() {
		return nil, invalidParam("dir", "dir is a folder: "+echoName(dir))
	}
	limit := p.Limit
	if limit <= 0 {
		limit = fileFindDefault
	}
	limit = min(limit, fileFindMax)
	ctx, cancel := context.WithTimeout(d.ctx, fileFindBudget)
	defer cancel()
	denied := d.findDenied(cs)
	words := strings.Fields(strings.ToLower(p.Query))
	var found []FoundFile
	var capped bool
	switch p.What {
	case "", "name", "recent":
		found, capped = findFiles(ctx, root, words, p.What == "recent", p.Hidden, limit, denied)
	case "changed":
		var err error
		if found, capped, err = changedFiles(ctx, root, words, limit, denied); err != nil {
			return nil, newVerbError(ErrVerbInternal, "git did not list the changes of "+echoName(dir)+": "+err.Error())
		}
	default:
		return nil, invalidParam("what", "what is name, recent or changed", "name", "recent", "changed")
	}
	if found == nil {
		found = []FoundFile{}
	}
	_, _, repo, git := gitstate.Locate(root)
	return map[string]any{"dir": root, "entries": found, "capped": capped, "git": git && repo != ""}, nil
}

func (d *Daemon) findDenied(cs *connState) func(string) bool {
	denied := d.linkWalkDenied(cs)
	if denied == nil {
		return nil
	}
	return func(p string) bool {
		if denied(p) {
			return true
		}
		fi, err := os.Lstat(p)
		return err == nil && fi.Mode()&fs.ModeSymlink != 0 && denied(realPath(p))
	}
}

func hasWords(rel string, words []string) bool {
	low := strings.ToLower(rel)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(low, w) })
}

func findScore(rel string, words []string) int {
	if len(words) == 0 {
		return 0
	}
	base := strings.ToLower(filepath.Base(rel))
	switch last := words[len(words)-1]; {
	case base == last:
		return 0
	case strings.HasPrefix(base, last):
		return 1
	case hasWords(base, words):
		return 2
	case strings.Contains(base, last):
		return 3
	}
	return 4
}

func findFiles(ctx context.Context, root string, words []string, recent, hidden bool, limit int, denied func(string) bool) ([]FoundFile, bool) {
	var out []FoundFile
	less := func(a, b FoundFile) int {
		if recent {
			return int(min(max(b.MTime-a.MTime, -1), 1))
		}
		if x, y := findScore(a.Rel, words), findScore(b.Rel, words); x != y {
			return x - y
		}
		if len(a.Rel) != len(b.Rel) {
			return len(a.Rel) - len(b.Rel)
		}
		return strings.Compare(a.Rel, b.Rel)
	}
	trim := func() {
		sortx.SortFunc(out, less)
		out = out[:min(len(out), limit)]
	}
	seen, more, stopped := 0, false, false
	_ = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if p == root {
			return err
		}
		if seen++; seen > fileFindScanMax || seen%256 == 0 && ctx.Err() != nil {
			stopped = true
			return errFindStop
		}
		name := de.Name()
		skip := err != nil || isPartName(name) || !hidden && strings.HasPrefix(name, ".") || de.IsDir() && fileFindSkip[name] || denied != nil && denied(p)
		if skip {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if recent && !de.Type().IsRegular() || !hasWords(rel, words) {
			return nil
		}
		fi, err := de.Info()
		if err != nil {
			return nil
		}
		out = append(out, FoundFile{FileInfo: describe(p, fi), Rel: rel})
		if len(out) >= 4*limit {
			trim()
			more = true
		}
		return nil
	})
	more = more || len(out) > limit
	trim()
	return out, stopped || more && !recent
}

func changedFiles(ctx context.Context, root string, words []string, limit int, denied func(string) bool) ([]FoundFile, bool, error) {
	if _, _, repo, ok := gitstate.Locate(root); !ok || repo == "" {
		return nil, false, nil
	}
	top, err := review.Git(ctx, root, nil, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, false, err
	}
	prefix := strings.TrimRight(top, "\r\n")
	st, err := review.GitHead(ctx, root, nil, fileFindGitMax, "-c", "core.fsmonitor=false", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".")
	if err != nil {
		return nil, false, err
	}
	var out []FoundFile
	fields := strings.Split(st, "\x00")
	for i := 0; i < len(fields); i++ {
		line := fields[i]
		if len(line) < 4 {
			continue
		}
		code, name := line[:2], line[3:]
		if code[0] == 'R' || code[0] == 'C' {
			i++
		}
		rel, under := strings.CutPrefix(name, prefix)
		if !under || !safeRel(rel) || !hasWords(rel, words) {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if denied != nil && denied(full) {
			continue
		}
		f := FoundFile{Rel: rel, Git: gitWord(code)}
		if fi, err := os.Lstat(full); err == nil {
			f.FileInfo = describe(full, fi)
		} else {
			f.Name, f.Path, f.Kind = filepath.Base(full), full, "file"
		}
		out = append(out, f)
	}
	sortx.SortFunc(out, func(a, b FoundFile) int { return strings.Compare(a.Rel, b.Rel) })
	return out[:min(len(out), limit)], len(out) > limit, nil
}

func gitWord(code string) string {
	switch {
	case code == "??":
		return "untracked"
	case strings.Contains(code, "D"):
		return "deleted"
	case strings.Contains(code, "R"):
		return "renamed"
	case strings.Contains(code, "A"):
		return "added"
	}
	return "modified"
}
