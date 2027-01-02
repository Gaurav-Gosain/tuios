package worktree

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
)

// Numstat is how much a worktree changed against a base: the files that
// differ and the lines added and removed in them. A binary file counts as a
// file with no lines.
type Numstat struct {
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// SnapshotTree writes the working state of the worktree at path as a git tree
// and returns its hash, with the untracked files larger than maxUntracked
// bytes left out and never read. It returns their paths, relative to path and
// sorted. Zero or less is no limit.
//
// The temporary index starts as a copy of the worktree's own, so git's stat
// cache holds and only the files that changed since the agent last touched
// the index are hashed again. A worktree with no index, or one git cannot use
// from a copy (a split index keeps part of itself beside the original), starts
// from HEAD instead, which hashes every tracked file.
//
// In a jj workspace the working state is jj's working-copy commit, recorded
// the way jj records it: git's index there is jj's export, and a sparse
// workspace leaves every path outside its patterns in it as if deleted. jj
// applies its own limit to new files, so nothing is reported skipped. A
// conflicted file is read from disk, with its markers.
func SnapshotTree(ctx context.Context, path string, maxUntracked int64) (string, []string, error) {
	if r := gitstate.Find(path); r.JJ {
		id, err := gitstate.JJCommit(ctx, r.Root, "@", true)
		if err != nil {
			return "", nil, err
		}
		tree, err := runCtx(ctx, path, nil, "rev-parse", "--verify", id+"^{tree}")
		if err != nil {
			return "", nil, err
		}
		tree, err = jjMaterialize(ctx, r.Root, strings.TrimSpace(tree))
		return tree, nil, err
	}
	skipped, err := largeUntracked(ctx, path, maxUntracked)
	if err != nil {
		return "", nil, err
	}
	tree, late, err := snapshotTreeExcluding(ctx, path, skipped, maxUntracked)
	if err != nil {
		return "", nil, err
	}
	return tree, mergeSkipped(skipped, late), nil
}

func jjMaterialize(ctx context.Context, root, tree string) (string, error) {
	out, err := runCtx(ctx, root, nil, "ls-tree", "-r", "-z", "--name-only", tree)
	if err != nil {
		return "", err
	}
	var drop, write []string
	seen := map[string]bool{}
	for p := range strings.SplitSeq(out, "\x00") {
		dir, rest, _ := strings.Cut(p, "/")
		switch {
		case p == "JJ-CONFLICT-README":
			drop = append(drop, p)
		case strings.HasPrefix(dir, ".jjconflict-") && rest != "":
			drop = append(drop, p)
			if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rest))); err == nil && !seen[rest] {
				seen[rest] = true
				write = append(write, rest)
			}
		}
	}
	if len(drop) == 0 {
		return tree, nil
	}
	tmp, ctx, err := newTemp(ctx, "index")
	if err != nil {
		return "", err
	}
	defer tmp.remove()
	index := filepath.Join(tmp.path, "index")
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := runCtx(ctx, root, env, "read-tree", tree); err != nil {
		return "", err
	}
	if _, err := runStdin(ctx, root, env, strings.Join(drop, "\x00")+"\x00", "update-index", "--force-remove", "-z", "--stdin"); err != nil {
		return "", err
	}
	if len(write) > 0 {
		if _, err := runStdin(ctx, root, env, strings.Join(write, "\x00")+"\x00", "update-index", "--add", "-z", "--stdin"); err != nil {
			return "", err
		}
	}
	out, err = runCtx(ctx, root, env, "write-tree")
	return strings.TrimSpace(out), err
}

func mergeSkipped(skipped, late []string) []string {
	if len(late) == 0 {
		return skipped
	}
	all := append(slices.Clone(skipped), late...)
	slices.Sort(all)
	return slices.Compact(all)
}

func snapshotTreeExcluding(ctx context.Context, path string, exclude []string, limit int64) (string, []string, error) {
	tmp, ctx, err := newTemp(ctx, "index")
	if err != nil {
		return "", nil, err
	}
	defer tmp.remove()
	return snapshotInto(ctx, path, exclude, limit, filepath.Join(tmp.path, "index"))
}

func snapshotInto(ctx context.Context, path string, exclude []string, limit int64, index string) (string, []string, error) {
	env := []string{"GIT_INDEX_FILE=" + index}
	if copyIndex(ctx, path, index) {
		if tree, late, err := addAndWriteTree(ctx, path, env, exclude, limit); err == nil {
			return tree, late, nil
		} else if ctx.Err() != nil {
			return "", nil, err
		}
	}
	_ = os.Remove(index)
	if _, err := runCtx(ctx, path, env, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		if _, err := runCtx(ctx, path, env, "read-tree", "HEAD"); err != nil {
			return "", nil, err
		}
	}
	return addAndWriteTree(ctx, path, env, exclude, limit)
}

func copyIndex(ctx context.Context, path, dest string) bool {
	out, err := runCtx(ctx, path, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return false
	}
	src := strings.TrimSpace(out)
	if src == "" {
		return false
	}
	if !filepath.IsAbs(src) {
		src = filepath.Join(path, src)
	}
	info, err := os.Stat(src)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(src)
	if err != nil || len(data) == 0 {
		return false
	}
	if os.WriteFile(dest, data, 0o600) != nil {
		return false
	}
	_ = os.Chtimes(dest, info.ModTime(), info.ModTime())
	return true
}

func addAndWriteTree(ctx context.Context, path string, env []string, exclude []string, limit int64) (string, []string, error) {
	late, err := stageAll(ctx, path, env, nil, exclude, limit)
	if err != nil {
		return "", nil, err
	}
	out, err := runCtx(ctx, path, env, "write-tree")
	if err != nil {
		return "", nil, err
	}
	return strings.TrimSpace(out), late, nil
}

// StageAll stages in the worktree at dir what git add --all would: each
// changed, removed and untracked file that is not ignored, under the
// pathspecs in specs ("." when there are none). The paths in exclude,
// relative to dir, are left out and never read. env is added to git's
// environment, so GIT_INDEX_FILE there names the index it stages into.
//
// It lists the paths with ls-files and stages them with update-index. git add
// looks inside each submodule's work tree with a git of its own, which reads
// that repository's own config, so its filters would run outside the settings
// childproc.Git gives. ls-files and update-index read only a submodule's
// commit.
//
// Changed and removed files are staged before new ones, so a folder that took
// the place of a file, or a link the place of a folder, does not meet the old
// entries in the index. A tracked file whose folder is now a link counts as
// removed, as git add counts it.
func StageAll(ctx context.Context, dir string, env, specs, exclude []string) error {
	_, err := stageAll(ctx, dir, env, specs, exclude, 0)
	return err
}

func stageAll(ctx context.Context, dir string, env, specs, exclude []string, limit int64) ([]string, error) {
	if len(specs) == 0 {
		specs = []string{"."}
	}
	args := append([]string{"ls-files", "-z", "-t", "--modified", "--deleted", "--others", "--exclude-standard", "--"}, specs...)
	out, err := runCtx(ctx, dir, env, args...)
	if err != nil {
		return nil, err
	}
	skip := make(map[string]bool, len(exclude))
	for _, p := range exclude {
		skip[filepath.ToSlash(p)] = true
	}
	var late, added, tracked []string
	linked := false
	seen, links := map[string]bool{}, map[string]bool{}
	for entry := range strings.SplitSeq(out, "\x00") {
		tag, p, _ := strings.Cut(entry, " ")
		if p == "" || skip[p] || seen[p] || strings.HasSuffix(p, "/") {
			continue
		}
		seen[p] = true
		switch {
		case tag == "?":
			if limit > 0 {
				info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p)))
				if err == nil && info.Mode().IsRegular() && info.Size() > limit {
					late = append(late, p)
					continue
				}
			}
			added = append(added, p)
		case behindLink(dir, p, links):
			linked = true
		default:
			tracked = append(tracked, p)
		}
	}
	if linked {
		if err := dropBehindLinks(ctx, dir, env, specs, links); err != nil {
			return late, err
		}
	}
	stage := slices.Concat(tracked, added)
	if len(stage) == 0 {
		return late, nil
	}
	if stageAllBeforeAdd != nil {
		stageAllBeforeAdd()
	}
	if _, err := runStdin(ctx, dir, env, strings.Join(stage, "\x00")+"\x00", "update-index", "--add", "--remove", "--replace", "-z", "--stdin"); err != nil {
		return late, err
	}
	grew, err := dropLargeStaged(ctx, dir, env, specs, added, limit)
	return append(late, grew...), err
}

var stageAllBeforeAdd func()

func dropBehindLinks(ctx context.Context, dir string, env, specs []string, links map[string]bool) error {
	out, err := runCtx(ctx, dir, env, append([]string{"ls-files", "-z", "--cached", "--"}, specs...)...)
	if err != nil {
		return err
	}
	var gone strings.Builder
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" && behindLink(dir, p, links) {
			gone.WriteString(p)
			gone.WriteByte(0)
		}
	}
	_, err = runStdin(ctx, dir, env, gone.String(), "update-index", "--force-remove", "-z", "--stdin")
	return err
}

func behindLink(dir, p string, links map[string]bool) bool {
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return false
	}
	parent := p[:i]
	if link, ok := links[parent]; ok {
		return link
	}
	link := behindLink(dir, parent, links)
	if !link {
		info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(parent)))
		link = err == nil && info.Mode()&os.ModeSymlink != 0
	}
	links[parent] = link
	return link
}

func dropLargeStaged(ctx context.Context, dir string, env, specs, paths []string, limit int64) ([]string, error) {
	if len(paths) == 0 || limit <= 0 {
		return nil, nil
	}
	want := make(map[string]bool, len(paths))
	for _, p := range paths {
		want[p] = true
	}
	out, err := runCtx(ctx, dir, env, append([]string{"ls-files", "-z", "--stage", "--"}, specs...)...)
	if err != nil {
		return nil, err
	}
	var oids, names []string
	for e := range strings.SplitSeq(out, "\x00") {
		meta, p, ok := strings.Cut(e, "\t")
		if !ok || !want[p] {
			continue
		}
		if f := strings.Fields(meta); len(f) == 3 && f[0] != "160000" {
			oids = append(oids, f[1])
			names = append(names, p)
		}
	}
	if len(oids) == 0 {
		return nil, nil
	}
	sizes, err := runStdin(ctx, dir, env, strings.Join(oids, "\n")+"\n", "cat-file", "--batch-check=%(objectsize)")
	if err != nil {
		return nil, err
	}
	var drop []string
	for i, line := range strings.Split(strings.TrimSuffix(sizes, "\n"), "\n") {
		if n, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64); err == nil && i < len(names) && n > limit {
			drop = append(drop, names[i])
		}
	}
	if len(drop) == 0 {
		return nil, nil
	}
	if _, err := runStdin(ctx, dir, env, strings.Join(drop, "\x00")+"\x00", "update-index", "--force-remove", "-z", "--stdin"); err != nil {
		return nil, err
	}
	return drop, nil
}

// WorkingNumstat counts what the worktree at path changed against base, a
// commit or ref: its commits and its uncommitted work together. Untracked
// files larger than maxUntracked bytes are not counted, as in SnapshotTree.
func WorkingNumstat(ctx context.Context, path, base string, maxUntracked int64) (Numstat, error) {
	if strings.HasPrefix(base, "-") {
		return Numstat{}, errfmt.Errorf("base %q is not a ref", base)
	}
	tree, _, err := SnapshotTree(ctx, path, maxUntracked)
	if err != nil {
		return Numstat{}, err
	}
	out, err := runCtx(ctx, path, nil, "diff", "--numstat", "--no-color", "--no-ext-diff", base, tree, "--")
	if err != nil {
		return Numstat{}, err
	}
	return ParseNumstat(out), nil
}

// ParseNumstat reads the output of git diff --numstat: one line per file,
// added and removed counts first, "-" for both on a binary file.
func ParseNumstat(out string) Numstat {
	var n Numstat
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.SplitN(strings.TrimRight(line, "\r"), "\t", 3)
		if len(fields) < 3 {
			continue
		}
		n.Files++
		if a, err := strconv.Atoi(fields[0]); err == nil {
			n.Added += a
		}
		if r, err := strconv.Atoi(fields[1]); err == nil {
			n.Removed += r
		}
	}
	return n
}

// DiffWorking is what the worktree at b has that the worktree at a does not:
// a unified diff of their working states, from a to b. Both must be worktrees
// of one repository, which share its object store. With stat it is the
// summary form. Untracked files larger than maxUntracked bytes are left out
// on both sides, as in SnapshotTree.
func DiffWorking(ctx context.Context, a, b string, stat bool, maxUntracked int64) (string, error) {
	ta, _, err := SnapshotTree(ctx, a, maxUntracked)
	if err != nil {
		return "", err
	}
	tb, _, err := SnapshotTree(ctx, b, maxUntracked)
	if err != nil {
		return "", err
	}
	args := []string{"diff", "--no-color", "--no-ext-diff"}
	if stat {
		args = append(args, "--stat")
	}
	args = append(args, ta, tb, "--")
	return runCtx(ctx, a, nil, args...)
}

// HeadCommitCtx is HeadCommit bounded by ctx.
func HeadCommitCtx(ctx context.Context, path string) (string, error) {
	if r := gitstate.Find(path); r.JJ {
		return gitstate.JJCommit(ctx, r.Root, "@-", false)
	}
	out, err := runCtx(ctx, path, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// WorkRevs names, for git, the work at path and base: HEAD and base as they
// are, or in a jj workspace the commit holding the work and base's commit,
// which jj resolves, since git there may have no refs to. In jj the answer is
// cached per operation log state, which is a directory read, so a listing
// polled every few seconds starts no jj for it until jj records something.
func WorkRevs(ctx context.Context, path, base string) (head, from string, err error) {
	r := gitstate.Find(path)
	if !r.JJ {
		return "HEAD", base, nil
	}
	ops, err := r.JJOps()
	if err != nil {
		return "", "", err
	}
	key := r.Root + "\x00" + base + "\x00" + ops
	workRevsMu.Lock()
	revs, hit := workRevsCache[key]
	workRevsMu.Unlock()
	if hit {
		return revs[0], revs[1], nil
	}
	if head, err = jjWorkHead(ctx, r.Root); err != nil {
		return "", "", err
	}
	if from, err = gitstate.JJCommit(ctx, r.Root, base, false); err != nil {
		return "", "", err
	}
	workRevsMu.Lock()
	if len(workRevsCache) >= mergedCacheCap {
		clear(workRevsCache)
	}
	workRevsCache[key] = [2]string{head, from}
	workRevsMu.Unlock()
	return head, from, nil
}

var (
	workRevsMu    sync.Mutex
	workRevsCache = map[string][2]string{}
)

// MergeBaseCtx is MergeBase bounded by ctx.
func MergeBaseCtx(ctx context.Context, path, a, b string) (string, error) {
	if strings.HasPrefix(a, "-") || strings.HasPrefix(b, "-") {
		return "", errfmt.Errorf("merge-base of %q and %q: not a ref", a, b)
	}
	out, err := runCtx(ctx, path, nil, "merge-base", a, b)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// AheadCtx is Ahead bounded by ctx.
func AheadCtx(ctx context.Context, path, base string) (int, error) {
	head, from, err := WorkRevs(ctx, path, base)
	if err != nil {
		return 0, err
	}
	if head == "HEAD" && from != "" {
		if t, ok := gitstate.Tips(path, from); ok && t[1] != "" && (t[1] == from || t[1] == t[2]) {
			return 0, nil
		}
	}
	out, err := runCtx(ctx, path, nil, "rev-list", "--count", from+".."+head)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// ChangesCtx is Changes bounded by ctx.
func ChangesCtx(ctx context.Context, path string) (int, error) {
	if gitstate.Find(path).JJ {
		return jjChanges(ctx, path)
	}
	out, err := runCtx(ctx, path, nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return 0, err
	}
	n := 0
	for line := range strings.SplitSeq(out, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n, nil
}

// ChangedPaths are the paths that differ between the trees, or commits, from
// and to, relative to root.
func ChangedPaths(ctx context.Context, root, from, to string) ([]string, error) {
	out, err := runCtx(ctx, root, nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	var paths []string
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

//go:noinline
func runCtx(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	return runGit(ctx, dir, env, nil, args...)
}
