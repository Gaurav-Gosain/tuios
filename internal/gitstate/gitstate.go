// Package gitstate reads the git facts a sidebar can usefully carry in a narrow
// column: which branch a directory is on, and how far that branch has drifted
// from its upstream.
//
// It does not report whether the tree is dirty, and that is a decision rather
// than an omission. Dirtiness is the one git fact that cannot be had without
// walking the working tree, so it is the one that makes a sidebar stutter on a
// large repository, and it is also the fact a person is least likely to be
// surprised by: you know whether you have edited something. Branch and
// divergence are the two you cannot know without being told.
//
// The cost model is the point of this package. Everything except the divergence
// counts is a file read: HEAD, one ref, and the config. Counting how far two
// commits have diverged needs the commit graph, so that part shells out to git,
// and it only shells out when the two commits have actually moved. Their hashes
// are read from files, so the check that decides whether to spend a subprocess
// is itself two file reads.
//
// A repository whose refs are in reftable has no ref files to read, and its
// HEAD and refs are asked of git instead. Those answers are kept until the
// reftable's table list changes, so that check is a file read too. See
// reftable.go.
//
// A jj workspace, colocated or not, is read through jj instead. See jj.go.
package gitstate

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
)

// State is what a rail row can say about a directory's repository.
type State struct {
	// Root is the working tree's own root directory.
	Root string
	// Repo is the repository's name, from its shared git directory: see
	// RepoName. Every linked worktree of a repository reports the same Repo.
	Repo string
	// Branch is the checked out branch. On a detached HEAD it is the short
	// hash and Detached is true, because a row still has to say something and
	// the hash is the only name there is.
	Branch   string
	Detached bool
	// Upstream is the remote-tracking ref the branch is set to follow, empty
	// when it follows nothing. A branch with no upstream is not behind by
	// zero, it is not comparable at all, and a row must not print an equals
	// sign for it.
	Upstream string
	// Ahead and Behind are commits on one side of the fork point and not the
	// other. Both are zero when Upstream is empty.
	Ahead, Behind int
	// The rest is said only about a jj workspace, where Branch names the
	// stack rather than a checked out branch and Upstream is "trunk()".
	// Unbookmarked is commits above the bookmark Branch names, which a push
	// of that bookmark leaves behind. Conflicts and Divergent are commits
	// between trunk and the working copy that jj lets stand without a word.
	Unbookmarked, Conflicts, Divergent int
}

// HasUpstream reports whether the divergence counts mean anything.
func (s State) HasUpstream() bool { return s.Upstream != "" }

const countTimeout = 2 * time.Second

const missTTL = 30 * time.Second

type entry struct {
	headSHA, upSHA string
	state          State
	ok             bool
}

var (
	mu     sync.Mutex
	cache  = map[string]entry{}
	misses = map[string]time.Time{}
)

// Read returns the state of the repository containing dir.
//
// The second return is false when dir is not in a repository, which is the
// common case for a pane sitting in a home directory and is therefore cached
// for a while rather than rediscovered by walking to the root every time.
//
// It is safe to call from several goroutines. It is not safe to call on the
// render path: the divergence counts can cost a subprocess.
func Read(dir string) (State, bool) {
	if dir == "" {
		return State{}, false
	}
	mu.Lock()
	missedAt, missed := misses[dir]
	mu.Unlock()
	if missed && time.Since(missedAt) < missTTL {
		return State{}, false
	}

	gitdir, commondir, root, ok := Locate(dir)
	if jroot, repoDir, jok := locateJJ(dir); jok && jjWins(jroot, root, ok) {
		if st, found := readJJ(jroot, repoDir); found {
			if missed {
				mu.Lock()
				delete(misses, dir)
				mu.Unlock()
			}
			return st, true
		}
	}
	if !ok {
		mu.Lock()
		misses[dir] = time.Now()
		mu.Unlock()
		return State{}, false
	}
	if missed {
		mu.Lock()
		delete(misses, dir)
		mu.Unlock()
	}

	mu.Lock()
	prev, hadPrev := cache[gitdir]
	mu.Unlock()

	branch, headSHA, detached := readHead(gitdir, commondir, root)
	if branch == "" && headSHA == "" {
		return State{}, false
	}

	st := State{
		Root:     root,
		Repo:     RepoName(commondir),
		Branch:   branch,
		Detached: detached,
	}
	if !detached {
		st.Upstream = upstreamOf(commondir, branch)
	}

	upSHA := ""
	if st.Upstream != "" {
		upSHA = resolveRef(gitdir, commondir, root, st.Upstream)
	}

	if hadPrev && prev.ok && prev.headSHA == headSHA && prev.upSHA == upSHA &&
		prev.state.Upstream == st.Upstream {
		st.Ahead, st.Behind = prev.state.Ahead, prev.state.Behind
		return st, true
	}

	if st.Upstream != "" && upSHA != "" && headSHA != "" && upSHA != headSHA {
		if a, b, err := countCommits(root, headSHA, upSHA); err == nil {
			st.Ahead, st.Behind = a, b
		}
	}

	mu.Lock()
	cache[gitdir] = entry{headSHA: headSHA, upSHA: upSHA, state: st, ok: true}
	mu.Unlock()
	return st, true
}

// Forget drops everything remembered about every repository. Tests use it so
// one case cannot see another's answers.
func Forget() {
	mu.Lock()
	clear(cache)
	clear(jjCache)
	clear(misses)
	mu.Unlock()
	reftableMu.Lock()
	clear(reftableCache)
	reftableMu.Unlock()
}

// Locate walks up from dir looking for the ".git" that marks a working tree,
// and answers where that tree's own git directory is, where the repository's
// shared one is, and where the tree starts. It only reads files.
//
// The two git directories are the same thing in a plain checkout and different
// in a linked worktree, where HEAD is per worktree and the remote-tracking refs
// are shared. Reading the branch from the shared directory would report the
// main checkout's branch on every worktree of the repository, which is exactly
// the case this is for. A ".git" file whose git directory has no commondir
// pointer also reports the two as the same.
//
// A ".git" directory with no HEAD is not a repository, and the walk goes on
// above it, as in git. The Codex sandbox leaves such empty directories in the
// folders it may write to.
//
// Any other ".git" ends the walk, whatever it is. A ".git" that is a
// symlink is followed, so a checkout whose git directory lives elsewhere reports
// its own branch. A broken one, a ".git" file with no "gitdir:" line, or any
// other kind of file answers "no tree" rather than moving up: git itself stops
// there, and the tree above is not the one dir is in.
func Locate(dir string) (gitdir, commondir, root string, ok bool) {
	dir = filepath.Clean(dir)
	for p := dir; ; {
		entry := filepath.Join(p, ".git")
		st, err := os.Lstat(entry)
		if err == nil && st.Mode()&os.ModeSymlink != 0 {
			if st, err = os.Stat(entry); err != nil {
				return "", "", "", false
			}
		}
		switch {
		case err != nil:
		case st.IsDir():
			if _, err := os.Lstat(filepath.Join(entry, "HEAD")); err == nil {
				return entry, entry, p, true
			}
		case !st.Mode().IsRegular():
			return "", "", "", false
		default:
			line, err := readFirstLine(entry)
			if err != nil {
				return "", "", "", false
			}
			target, found := strings.CutPrefix(line, "gitdir:")
			if !found {
				return "", "", "", false
			}
			gd := strings.TrimSpace(target)
			if !filepath.IsAbs(gd) {
				gd = filepath.Join(p, gd)
			}
			gd = filepath.Clean(gd)
			return gd, commonDirOf(gd), p, true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", "", "", false
		}
		p = parent
	}
}

func commonDirOf(gitdir string) string {
	data, err := ReadSmall(filepath.Join(gitdir, "commondir"))
	if err != nil {
		return gitdir
	}
	rel := strings.TrimSpace(string(data))
	if rel == "" {
		return gitdir
	}
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	return filepath.Clean(filepath.Join(gitdir, rel))
}

func readHead(gitdir, commondir, root string) (branch, sha string, detached bool) {
	line, err := readFirstLine(filepath.Join(gitdir, "HEAD"))
	if err != nil {
		return "", "", false
	}
	if IsReftableHead(line) {
		return ReftableHead(gitdir, commondir, root)
	}
	ref, isSymbolic := strings.CutPrefix(line, "ref:")
	if !isSymbolic {
		if len(line) >= 7 {
			return line[:7], line, true
		}
		return "", "", false
	}
	ref = strings.TrimSpace(ref)
	return strings.TrimPrefix(ref, "refs/heads/"), resolveRef(gitdir, commondir, root, ref), false
}

func resolveRef(gitdir, commondir, root, ref string) string {
	if usesReftable(commondir) {
		return reftableRef(gitdir, commondir, root, ref)
	}
	for _, base := range []string{gitdir, commondir} {
		if data, err := ReadSmall(filepath.Join(base, filepath.FromSlash(ref))); err == nil {
			if sha := strings.TrimSpace(string(data)); sha != "" {
				return sha
			}
		}
	}
	f, err := Open(filepath.Join(commondir, "packed-refs"))
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' || line[0] == '^' {
			continue
		}
		sha, name, found := strings.Cut(line, " ")
		if found && name == ref {
			return sha
		}
	}
	_ = sc.Err()
	return ""
}

func isFullHex(s string) bool {
	return (len(s) == 40 || len(s) == 64) && isHex(s)
}

func hasRootRef(gitdir, commondir, name string) bool {
	rel := filepath.FromSlash(name)
	if fi, err := os.Lstat(filepath.Join(gitdir, rel)); err == nil && !fi.IsDir() {
		return true
	}
	if commondir != gitdir {
		if fi, err := os.Lstat(filepath.Join(commondir, rel)); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

// Tips reads HEAD and optionally a local branch base from ref files without
// starting git. The returned array holds [headBranch, headSHA, baseSHA].
func Tips(dir, base string) (out [3]string, ok bool) {
	gitdir, commondir, _, found := Locate(dir)
	if !found || usesReftable(commondir) {
		return out, false
	}
	line, err := readFirstLine(filepath.Join(gitdir, "HEAD"))
	if err != nil || IsReftableHead(line) {
		return out, false
	}
	if ref, sym := strings.CutPrefix(line, "ref:"); sym {
		ref = strings.TrimSpace(ref)
		b, local := strings.CutPrefix(ref, "refs/heads/")
		if !local || b == "" {
			return out, false
		}
		out[0] = b
		out[1] = resolveRef(gitdir, commondir, "", ref)
		if out[1] != "" && !isFullHex(out[1]) {
			return out, false
		}
	} else if isFullHex(line) {
		out[1] = line
	} else {
		return out, false
	}
	if base == "" {
		return out, true
	}
	if out[1] == "" || base[0] == '-' || strings.Contains(base, "..") || strings.ContainsAny(base, " \t\r\n~^:?*[\\@{") {
		return out, false
	}
	if strings.HasPrefix(base, "refs/") || hasRootRef(gitdir, commondir, base) {
		return out, false
	}
	if resolveRef(gitdir, commondir, "", "refs/"+base) != "" || resolveRef(gitdir, commondir, "", "refs/tags/"+base) != "" {
		return out, false
	}
	if isFullHex(base) {
		if strings.EqualFold(base, out[1]) {
			out[2] = out[1]
			return out, true
		}
		return out, false
	}
	out[2] = resolveRef(gitdir, commondir, "", "refs/heads/"+base)
	if !isFullHex(out[2]) {
		out[2] = ""
		return out, true
	}
	return out, true
}

func upstreamOf(commondir, branch string) string {
	f, err := Open(filepath.Join(commondir, "config"))
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	want := `[branch "` + branch + `"]`
	inSection := false
	remote, merge := "", ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inSection = line == want
			continue
		}
		if !inSection {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		switch strings.TrimSpace(key) {
		case "remote":
			remote = strings.TrimSpace(value)
		case "merge":
			merge = strings.TrimSpace(value)
		}
	}
	_ = sc.Err()
	if remote == "" || merge == "" {
		return ""
	}
	if remote == "." {
		return merge
	}
	return "refs/remotes/" + remote + "/" + strings.TrimPrefix(merge, "refs/heads/")
}

var countCommits = func(root, head, upstream string) (ahead, behind int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), countTimeout)
	defer cancel()
	cmd := childproc.Git(ctx, root, "rev-list", "--left-right", "--count", head+"..."+upstream)
	cmd.Env = append(cmd.Env, "GIT_PAGER=cat", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(string(out))
	if len(fields) != 2 {
		return 0, 0, nil
	}
	ahead, _ = strconv.Atoi(fields[0])
	behind, _ = strconv.Atoi(fields[1])
	return ahead, behind, nil
}

// Dirty is how many paths are staged, changed in the working tree, and not
// tracked at all.
type Dirty struct {
	Staged, Modified, Untracked int
}

// Any reports whether there is anything to say.
func (d Dirty) Any() bool { return d.Staged > 0 || d.Modified > 0 || d.Untracked > 0 }

// ReadDirty counts the paths git would report as changed.
//
// This is deliberately a separate call from Read, and it is the expensive one.
// Everything Read answers comes from a handful of file reads because a branch
// and a divergence are recorded facts. Dirtiness is not recorded anywhere: the
// only way to know is to compare the working tree against the index, which
// means walking the tree. On a large repository that is the thing that makes a
// sidebar stutter, so the caller decides whether to pay for it rather than
// getting it folded into an answer it did not ask for.
//
// Not cached here either, for the same reason the hash check does not help: a
// file changes without any commit moving, so there is no cheap fingerprint to
// gate it on. The caller's refresh interval is the only bound.
func ReadDirty(root string) (Dirty, bool) {
	if root == "" {
		return Dirty{}, false
	}
	if st, err := os.Stat(filepath.Join(root, ".jj")); err == nil && st.IsDir() {
		return Dirty{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), countTimeout)
	defer cancel()
	cmd := childproc.Git(ctx, root, "status", "--porcelain",
		"--untracked-files=normal", "--no-renames")
	cmd.Env = append(cmd.Env, "GIT_PAGER=cat", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return Dirty{}, false
	}

	var d Dirty
	for line := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
		if len(line) < 2 {
			continue
		}
		if line[0] == '?' && line[1] == '?' {
			d.Untracked++
			continue
		}
		if line[0] != ' ' {
			d.Staged++
		}
		if line[1] != ' ' {
			d.Modified++
		}
	}
	return d, true
}
