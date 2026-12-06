package review

import (
	"errors"
	"slices"
)

// HunkStage says where the lines of a hunk sit against the index: InWork for
// lines not staged yet, InIndex for lines staged. A hunk staged in part has
// both.
type HunkStage uint8

// Hunk stage marks.
const (
	InWork HunkStage = 1 << iota
	InIndex
)

// ErrNothingToStage is the error of a stage or an unstage of a hunk that has
// no line on that side of the index.
var ErrNothingToStage = errors.New("nothing to change")

// DiffCall runs review-diff with params and returns its files. A client
// passes its own verb call, so the TUI and guios match hunks the same way.
type DiffCall func(params map[string]any) ([]File, error)

// Index is the two index diffs of one pane's worktree, by path: Unstaged
// (index to working state) and Staged (HEAD to index).
type Index struct {
	Unstaged, Staged map[string]*File
}

// IndexFiles reads one index diff of the pane's worktree through call. mode
// is IndexUnstaged or IndexStaged. path, when set, limits the diff to one
// file.
func IndexFiles(call DiffCall, sess, win, mode, path string) (map[string]*File, error) {
	params := map[string]any{"session": sess, "window": win, "index": mode}
	if path != "" {
		params["paths"] = []string{path}
	}
	files, err := call(params)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*File, len(files))
	for i := range files {
		out[files[i].Path] = &files[i]
	}
	return out, nil
}

// ReadIndex reads both index diffs of the pane's worktree.
func ReadIndex(call DiffCall, sess, win string) (*Index, error) {
	u, err := IndexFiles(call, sess, win, IndexUnstaged, "")
	if err != nil {
		return nil, err
	}
	s, err := IndexFiles(call, sess, win, IndexStaged, "")
	if err != nil {
		return nil, err
	}
	return &Index{Unstaged: u, Staged: s}, nil
}

// Marks returns the stage mark of each hunk of f, a file of the pane's whole
// diff. A nil Index gives no marks.
func (x *Index) Marks(f *File) []HunkStage {
	if x == nil || f == nil {
		return nil
	}
	u, s := x.Unstaged[f.Path], x.Staged[f.Path]
	marks := make([]HunkStage, len(f.Hunks))
	for i := range f.Hunks {
		want := MatchKeys(&f.Hunks[i], false, nil)
		if h, _ := Match(u, nil, want, false); h != nil {
			marks[i] |= InWork
		}
		if h, _ := Match(s, u, want, true); h != nil {
			marks[i] |= InIndex
		}
	}
	return marks
}

// MatchKeys keys each changed line of h by its place in the working file:
// 2*line for a removed line and 2*line+1 for an added one, mapped to the
// line's index in h. With carry, h is a hunk of the staged diff, and its
// positions are carried through u, the unstaged diff, into the working file.
func MatchKeys(h *Hunk, carry bool, u *File) map[int]int {
	keys := map[int]int{}
	next := h.NewStart
	if h.NewLines == 0 {
		next++
	}
	for i, ln := range h.Lines {
		pos, add := next, 0
		switch ln.Op {
		case OpAdd:
			pos, add = ln.New, 1
			next = ln.New + 1
		case OpDelete:
		default:
			next = ln.New + 1
			continue
		}
		if carry {
			pos = IndexToWork(u, pos)
		}
		keys[2*pos+add] = i
	}
	return keys
}

// IndexToWork carries line pos of the index through u, the unstaged diff of
// the same file, to its line in the working file.
func IndexToWork(u *File, pos int) int {
	if u == nil {
		return pos
	}
	off := 0
	for hi := range u.Hunks {
		h := &u.Hunks[hi]
		if h.OldLines == 0 && pos <= h.OldStart || pos < h.OldStart {
			break
		}
		if pos < h.OldStart+h.OldLines {
			next := h.NewStart
			if h.NewLines == 0 {
				next++
			}
			for _, ln := range h.Lines {
				if ln.Old == pos {
					if ln.Op == OpContext {
						return ln.New
					}
					return next
				}
				if ln.Op != OpDelete {
					next = ln.New + 1
				}
			}
			return pos + off
		}
		off += h.NewLines - h.OldLines
	}
	return pos + off
}

// Match finds the first hunk of x, an index diff of one file, that has a
// line of want (MatchKeys of a hunk of the whole diff). It returns the hunk
// and the indexes of its lines in want, sorted. carry is true when x is the
// staged diff, and u is then the unstaged diff of the same file.
func Match(x, u *File, want map[int]int, carry bool) (*Hunk, []int) {
	if x == nil {
		return nil, nil
	}
	for i := range x.Hunks {
		var lines []int
		for key, line := range MatchKeys(&x.Hunks[i], carry, u) {
			if _, ok := want[key]; ok {
				lines = append(lines, line)
			}
		}
		if len(lines) > 0 {
			slices.Sort(lines)
			return &x.Hunks[i], lines
		}
	}
	return nil, nil
}

// StageParams fills the hunk and lines of a review-stage call for hunk, a
// hunk of path in the pane's whole diff. It reads the index diff the action
// works on again, so the hunk header matches the index as it is now. It
// returns ErrNothingToStage when no line of hunk is on that side.
func StageParams(call DiffCall, sess, win, path string, hunk *Hunk, unstage bool, params map[string]any) error {
	u, err := IndexFiles(call, sess, win, IndexUnstaged, path)
	if err != nil {
		return err
	}
	x := u[path]
	if unstage {
		s, err := IndexFiles(call, sess, win, IndexStaged, path)
		if err != nil {
			return err
		}
		x = s[path]
	}
	h, lines := Match(x, u[path], MatchKeys(hunk, false, nil), unstage)
	if h == nil {
		return ErrNothingToStage
	}
	params["hunk"] = h.Header
	if len(lines) < len(h.Changes()) {
		params["lines"] = lines
	}
	return nil
}
