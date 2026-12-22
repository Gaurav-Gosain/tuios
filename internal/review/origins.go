package review

import (
	"context"
	"strconv"
	"strings"
)

// OriginStep is one step of the chain: the tree before it, the tree after it,
// and the author it credits, an index the caller gives meaning to. Judge,
// when set, is asked about each line the step added, by its path and text:
// whether the author made it, may not have, or did not. A line the author
// did not make goes to Person: the person while the step ran.
type OriginStep struct {
	From, To string
	Author   int
	Person   int
	Judge    func(path, text string) Verdict
}

// Verdict is what a step's judge says of a line it added.
type Verdict int

const (
	// Made: the line is the step's author's.
	Made Verdict = iota
	// Unsure: the line is credited to the step's author, marked as one the
	// author may not have made.
	Unsure
	// NotMade: the line is the person's, not the step's author's: the
	// step's Person.
	NotMade
	// PersonUnsure: the line is credited to the step's Person, marked as
	// one the step's author may have made with a tool.
	PersonUnsure
)

type owner struct {
	author int
	unsure bool
}

// OriginDiffs reads the diff of each step, for the paths given. read caches
// a step's diff: the steps between checkpoints never change, so a read of the
// work tree again redoes only the last.
type OriginDiffs func(ctx context.Context, from, to string, paths []string) (string, error)

// StepDiff is the diff of one step, as Origins reads it: no context, no
// rename detection, so a moved file is one removed and one added.
func StepDiff(ctx context.Context, dir, from, to string, paths []string) (string, error) {
	args := []string{"-c", "core.quotePath=false", "-c", bigFileThreshold, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-relative", "--no-renames", "-U0", from, to}
	return git(ctx, dir, nil, append(args, pathspec(paths)...)...)
}

// Origins sets Line.Origin on the added lines of files: the Author of the
// step that last added the line, plus one, so 0 stays "not known". A line no
// step added gets last+1: it was made after the last step, by whoever the
// caller says that is. A removed line gets the origin most of its hunk's
// added lines have, or last+1 in a hunk that only removes.
func Origins(ctx context.Context, files []File, steps []OriginStep, read OriginDiffs, last int) error {
	var paths []string
	for _, f := range files {
		if !f.Skipped && !f.Binary && !f.Truncated {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	owners := map[string]map[int]owner{}
	for _, s := range steps {
		out, err := read(ctx, s.From, s.To, paths)
		if err != nil {
			return err
		}
		applyStep(owners, out, s)
	}
	for i := range files {
		f := &files[i]
		own := owners[f.Path]
		for h := range f.Hunks {
			lines := f.Hunks[h].Lines
			count := map[int]int{}
			for l := range lines {
				ln := &lines[l]
				if ln.Op != "add" {
					continue
				}
				if a, ok := own[ln.New]; ok {
					ln.Origin, ln.Unsure = a.author+1, a.unsure
				} else {
					ln.Origin = last + 1
				}
				count[ln.Origin]++
			}
			main := last + 1
			for o, n := range count {
				if n > count[main] || n == count[main] && o < main {
					main = o
				}
			}
			for l := range lines {
				if lines[l].Op == "delete" {
					lines[l].Origin = main
				}
			}
		}
	}
	return nil
}

type stepHunk struct{ a, b, c, d int }

func applyStep(owners map[string]map[int]owner, diff string, s OriginStep) {
	path, old := "", ""
	var hunks []stepHunk
	var added []owner
	flush := func() {
		if path == "" {
			return
		}
		owners[path] = moveOwners(owners[path], hunks, added)
		path, hunks, added = "", nil, nil
	}
	judge := func(text string) owner {
		if s.Judge == nil {
			return owner{author: s.Author}
		}
		switch s.Judge(path, text) {
		case Unsure:
			return owner{author: s.Author, unsure: true}
		case NotMade:
			return owner{author: s.Person}
		case PersonUnsure:
			return owner{author: s.Person, unsure: true}
		}
		return owner{author: s.Author}
	}
	for line := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flush()
		case strings.HasPrefix(line, "--- "):
			old = stepPath("a/", strings.TrimPrefix(line, "--- "))
		case strings.HasPrefix(line, "+++ "):
			p := strings.TrimPrefix(line, "+++ ")
			if p == "/dev/null" {
				delete(owners, old)
				path = ""
				continue
			}
			path = stepPath("b/", p)
		case strings.HasPrefix(line, "@@ "):
			if h, ok := parseStepHunk(line); ok {
				hunks = append(hunks, h)
			}
		case path != "" && len(hunks) > 0 && strings.HasPrefix(line, "+"):
			added = append(added, judge(strings.TrimPrefix(line, "+")))
		}
	}
	flush()
}

func stepName(prefix, path string) string {
	if strings.ContainsFunc(path, func(r rune) bool { return r < ' ' || r == 0x7f || r == '"' || r == '\\' }) {
		return strconv.Quote(prefix + path)
	}
	return prefix + path
}

func stepPath(prefix, name string) string {
	name = strings.TrimSuffix(name, "\t")
	if strings.HasPrefix(name, "\"") {
		if plain, err := strconv.Unquote(name); err == nil {
			name = plain
		}
	}
	return strings.TrimPrefix(name, prefix)
}

func moveOwners(own map[int]owner, hunks []stepHunk, added []owner) map[int]owner {
	out := make(map[int]owner, len(own))
	for l, a := range own {
		shift, gone := 0, false
		for _, h := range hunks {
			switch {
			case h.b > 0 && l >= h.a && l < h.a+h.b:
				gone = true
			case h.b > 0 && h.a+h.b-1 < l, h.b == 0 && h.a < l:
				shift += h.d - h.b
			}
		}
		if !gone {
			out[l+shift] = a
		}
	}
	i := 0
	for _, h := range hunks {
		for n := h.c; n < h.c+h.d; n++ {
			if i < len(added) {
				out[n] = added[i]
			}
			i++
		}
	}
	return out
}

func parseStepHunk(line string) (stepHunk, bool) {
	f := strings.Fields(line)
	if len(f) < 3 {
		return stepHunk{}, false
	}
	a, b, ok1 := stepRange(strings.TrimPrefix(f[1], "-"))
	c, d, ok2 := stepRange(strings.TrimPrefix(f[2], "+"))
	return stepHunk{a, b, c, d}, ok1 && ok2
}

func stepRange(s string) (start, n int, ok bool) {
	head, tail, found := strings.Cut(s, ",")
	start, err := strconv.Atoi(head)
	if err != nil {
		return 0, 0, false
	}
	n = 1
	if found {
		if n, err = strconv.Atoi(tail); err != nil {
			return 0, 0, false
		}
	}
	return start, n, true
}
