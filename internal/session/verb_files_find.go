package session

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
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
	words := strings.Fields(strings.ToLower(p.Query))
	var found []FoundFile
	var capped bool
	switch p.What {
	case "", "name", "recent":
		found, capped = findFiles(ctx, root, words, p.What == "recent", p.Hidden, limit, d.linkWalkDenied(cs))
	case "changed":
		var err error
		if found, capped, err = changedFiles(ctx, root, words, limit, d.findDenied(cs)); err != nil {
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

func isASCIIString(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLowerByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func eqFoldASCII(s, lowerWord string) bool {
	if len(s) != len(lowerWord) {
		return false
	}
	for i := range len(s) {
		if asciiLowerByte(s[i]) != lowerWord[i] {
			return false
		}
	}
	return true
}

func hasPrefixFoldASCII(s, lowerWord string) bool {
	if len(s) < len(lowerWord) {
		return false
	}
	for i := range len(lowerWord) {
		if asciiLowerByte(s[i]) != lowerWord[i] {
			return false
		}
	}
	return true
}

func containsFoldASCII(s, lowerWord string) bool {
	n := len(lowerWord)
	if n == 0 {
		return true
	}
	if len(s) < n {
		return false
	}
	first := lowerWord[0]
	firstUpper := first
	if first >= 'a' && first <= 'z' {
		firstUpper = first - ('a' - 'A')
	}
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		c := s[i]
		if c != first && c != firstUpper {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			if asciiLowerByte(s[i+j]) != lowerWord[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func allWordsASCII(words []string) bool {
	for _, w := range words {
		if !isASCIIString(w) {
			return false
		}
	}
	return true
}

func hasWords(rel string, words []string) bool {
	if len(words) == 0 {
		return true
	}
	low := strings.ToLower(rel)
	for _, w := range words {
		if !strings.Contains(low, w) {
			return false
		}
	}
	return true
}

func hasWordsFast(rel string, words []string, asciiWords bool) bool {
	if len(words) == 0 {
		return true
	}
	if asciiWords && isASCIIString(rel) {
		for _, w := range words {
			if !containsFoldASCII(rel, w) {
				return false
			}
		}
		return true
	}
	return hasWords(rel, words)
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

func findScoreFast(rel string, words []string, asciiWords bool) int {
	if len(words) == 0 {
		return 0
	}
	base := rel
	if slash := strings.LastIndexByte(rel, '/'); slash >= 0 {
		base = rel[slash+1:]
	}
	if !asciiWords || !isASCIIString(base) {
		return findScore(rel, words)
	}
	last := words[len(words)-1]
	switch {
	case eqFoldASCII(base, last):
		return 0
	case hasPrefixFoldASCII(base, last):
		return 1
	case hasWordsFast(base, words, true):
		return 2
	case containsFoldASCII(base, last):
		return 3
	}
	return 4
}

type findCandidate struct {
	path  string
	rel   string
	score int
	mtime int64
	info  fs.FileInfo
}

func matchWordsInDir(relPrefix, name string, words []string, asciiWords, prefixASCII bool, prefixMatched uint64) bool {
	if len(words) == 0 {
		return true
	}
	if asciiWords && prefixASCII && isASCIIString(name) {
		var rel string
		for i, w := range words {
			if i < 64 && prefixMatched&(1<<i) != 0 {
				continue
			}
			if containsFoldASCII(name, w) {
				continue
			}
			if relPrefix == "" {
				return false
			}
			if rel == "" {
				rel = relPrefix + name
			}
			if !containsFoldASCII(rel, w) {
				return false
			}
		}
		return true
	}
	return hasWords(relPrefix+name, words)
}

func findFiles(ctx context.Context, root string, words []string, recent, hidden bool, limit int, denied func(string) bool) ([]FoundFile, bool) {
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return nil, false
	}
	asciiWords := allWordsASCII(words)
	const sep = string(os.PathSeparator)
	rootPrefix := root
	if !strings.HasSuffix(rootPrefix, sep) {
		rootPrefix += sep
	}
	cands := make([]findCandidate, 0, min(4*limit, 1024))
	less := func(a, b findCandidate) int {
		if recent {
			return int(min(max(b.mtime-a.mtime, -1), 1))
		}
		if a.score != b.score {
			return a.score - b.score
		}
		if len(a.rel) != len(b.rel) {
			return len(a.rel) - len(b.rel)
		}
		return strings.Compare(a.rel, b.rel)
	}
	seen, more, stopped := 0, false, false
	trim := func() {
		sortx.SortFunc(cands, less)
		kept := cands[:0]
		for _, c := range cands {
			if c.info == nil {
				fi, err := os.Lstat(c.path)
				if err != nil {
					continue
				}
				c.info = fi
			}
			if len(kept) == limit {
				more = true
				break
			}
			kept = append(kept, c)
		}
		clear(cands[len(kept):])
		cands = kept
	}
	var walk func(dir, relPrefix string) bool
	walk = func(dir, relPrefix string) bool {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return false
		}

		prefixASCII := asciiWords && isASCIIString(relPrefix)
		var prefixMatched uint64
		if prefixASCII && relPrefix != "" {
			for i, w := range words {
				if i < 64 && containsFoldASCII(relPrefix, w) {
					prefixMatched |= 1 << i
				}
			}
		}
		dirPrefix := dir
		if !strings.HasSuffix(dirPrefix, sep) {
			dirPrefix += sep
		}

		for _, de := range entries {
			if seen++; seen > fileFindScanMax || seen%256 == 0 && ctx.Err() != nil {
				stopped = true
				return true
			}
			name := de.Name()
			isDir := de.IsDir()
			if isPartName(name) || !hidden && strings.HasPrefix(name, ".") || isDir && fileFindSkip[name] {
				continue
			}
			var p string
			if denied != nil {
				p = dirPrefix + name
				if denied(p) || (de.Type()&fs.ModeSymlink != 0 && denied(realPath(p))) {
					continue
				}
			}
			if isDir {
				if p == "" {
					p = dirPrefix + name
				}
				if walk(p, relPrefix+name+"/") {
					return true
				}
			}
			if recent && !de.Type().IsRegular() {
				continue
			}
			if !matchWordsInDir(relPrefix, name, words, asciiWords, prefixASCII, prefixMatched) {
				continue
			}
			if p == "" {
				p = dirPrefix + name
			}
			rel := p[len(rootPrefix):]
			if os.PathSeparator != '/' {
				rel = filepath.ToSlash(rel)
			}
			cand := findCandidate{path: p, rel: rel}
			if recent {
				fi, err := de.Info()
				if err != nil {
					continue
				}
				cand.mtime = fi.ModTime().UnixMilli()
				cand.info = fi
			} else {
				cand.score = findScoreFast(rel, words, asciiWords)
			}
			cands = append(cands, cand)
			if len(cands) >= 4*limit {
				trim()
			}
		}
		return false
	}
	walk(root, "")
	trim()
	out := make([]FoundFile, 0, len(cands))
	for _, c := range cands {
		out = append(out, FoundFile{FileInfo: describe(c.path, c.info), Rel: c.rel})
	}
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
	type changedCand struct {
		rel  string
		full string
		code string
	}
	asciiWords := allWordsASCII(words)
	var cands []changedCand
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
		if !under || !safeRel(rel) || !hasWordsFast(rel, words, asciiWords) {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if denied != nil && denied(full) {
			continue
		}
		cands = append(cands, changedCand{rel: rel, full: full, code: code})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].rel < cands[j].rel })
	capped := len(cands) > limit
	if capped {
		cands = cands[:limit]
	}
	out := make([]FoundFile, 0, len(cands))
	for _, c := range cands {
		f := FoundFile{Rel: c.rel, Git: gitWord(c.code)}
		if fi, err := os.Lstat(c.full); err == nil {
			f.FileInfo = describe(c.full, fi)
		} else {
			f.Name, f.Path, f.Kind = filepath.Base(c.full), c.full, "file"
		}
		out = append(out, f)
	}
	return out, capped, nil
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
