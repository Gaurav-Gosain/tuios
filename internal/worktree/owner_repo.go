package worktree

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
)

// Home is the repository a folder belongs to, as OwnerRepo proves it. Every
// path is absolute with its symlinks resolved.
type Home struct {
	// Dir is the folder that was asked about.
	Dir string
	// Root is the checkout Dir is in: the main one or a linked worktree.
	Root string
	// Repo is the main checkout, or the directory of a bare repository.
	Repo string
	// GitDir is the git directory every checkout of Repo shares.
	GitDir string
}

// OwnerRepo says which repository dir belongs to, for a caller that gives the
// folder what the person gave the repository. A linked worktree counts only
// when both sides say so: its .git file names a directory in the repository's
// own worktrees folder, and that directory names this .git file. A folder
// from elsewhere can carry a .git file with a guessed path, and the repository
// does not name it back. A submodule, a .git that is a symlink and a git
// directory kept elsewhere belong to nothing here. It never runs git.
func OwnerRepo(dir string) (Home, bool) {
	if !filepath.IsAbs(dir) {
		return Home{}, false
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Home{}, false
	}
	gitdir, common, root, ok := gitstate.Locate(dir)
	if !ok {
		return Home{}, false
	}
	entry := filepath.Join(root, ".git")
	st, err := os.Lstat(entry)
	if err != nil {
		return Home{}, false
	}
	if st.IsDir() {
		if gitdir != entry || common != entry {
			return Home{}, false
		}
		return Home{Dir: dir, Root: root, Repo: root, GitDir: entry}, true
	}
	if !st.Mode().IsRegular() || gitdir == common {
		return Home{}, false
	}
	if gitdir, err = filepath.EvalSymlinks(gitdir); err != nil {
		return Home{}, false
	}
	if common, err = filepath.EvalSymlinks(common); err != nil {
		return Home{}, false
	}
	if filepath.Dir(gitdir) != filepath.Join(common, "worktrees") {
		return Home{}, false
	}
	data, err := gitstate.ReadSmall(filepath.Join(gitdir, "gitdir"))
	if err != nil {
		return Home{}, false
	}
	back := strings.TrimSpace(string(data))
	if back == "" {
		return Home{}, false
	}
	if !filepath.IsAbs(back) {
		back = filepath.Join(gitdir, back)
	}
	if back, err = filepath.EvalSymlinks(back); err != nil || back != entry {
		return Home{}, false
	}
	repo := common
	if filepath.Base(common) == ".git" {
		repo = filepath.Dir(common)
	}
	return Home{Dir: dir, Root: root, Repo: repo, GitDir: common}, true
}
