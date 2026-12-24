package session

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// ErrVerbRepoNotFound reports a repo_url that matches no checkout on this
// machine, and no clone was asked for. Its remedy is clone, a repos_root, or
// a directory, which is why it does not share a code with git_failed.
const ErrVerbRepoNotFound = "repo_not_found"

const (
	linkCapSpawn   = config.LinkAllowOpen
	linkCapReadOut = config.LinkAllowWrite
)

func (d *Daemon) checkLinkPolicy(cs *connState, capability, verb string) *verbError {
	if cs == nil || !cs.viaLink {
		return nil
	}
	return d.checkLinkCaps(cs, verb, []string{capability})
}

type repoSource struct {
	Repo      string `json:"repo"`
	RepoURL   string `json:"repo_url"`
	ReposRoot string `json:"repos_root"`
	Clone     bool   `json:"clone"`
}

func (r repoSource) named() bool {
	return strings.TrimSpace(r.Repo) != "" || strings.TrimSpace(r.RepoURL) != ""
}

func (d *Daemon) resolveRepoSource(cs *connState, verb string, src repoSource, beforeClone func() *verbError) (root string, cloned bool, verr *verbError) {
	repo := strings.TrimSpace(src.Repo)
	url := strings.TrimSpace(src.RepoURL)
	switch {
	case repo != "" && url != "":
		return "", false, invalidParam("repo_url", "pass repo or repo_url, not both: one names a directory on this machine, the other a repository by its origin")
	case url == "" && (src.ReposRoot != "" || src.Clone):
		return "", false, invalidParam("repo_url", "repos_root and clone only mean something with repo_url")
	case url == "":
		root, verr := d.boundRepo(cs, verb, repo)
		return root, false, verr
	}

	roots := worktree.DefaultSearchRoots(userHome())
	cloneInto := worktree.CloneDir()
	if src.ReposRoot != "" {
		dir, verr := reposRootParam(src.ReposRoot)
		if verr != nil {
			return "", false, verr
		}
		roots = []worktree.SearchRoot{{Dir: dir, Depth: 3}}
		cloneInto = dir
	}
	found := worktree.FindByOrigin(roots, url)
	switch {
	case len(found) == 1:
		if d.unlimited(cs) {
			return found[0], false, nil
		}
		root, verr := d.boundRepo(cs, verb, found[0])
		return root, false, verr
	case len(found) > 1:
		return "", false, hintedVerbError(ErrVerbInvalidParams, "more than one checkout on this machine has the origin "+echoName(url), &VerbHint{
			Param:     "repo",
			Available: found,
			Detail:    "Name the one to use with repo. Nothing is picked for you, so an agent does not end up working in the wrong copy.",
		})
	}
	if !src.Clone {
		where := "the usual source directories under " + userHome()
		if src.ReposRoot != "" {
			where = src.ReposRoot
		}
		return "", false, verbErrParam(ErrVerbRepoNotFound, "no checkout on this machine has the origin "+echoName(url)+". Looked under "+where+".", "repo_url", "Pass clone to clone it, repos_root to look somewhere else, or repo to name the directory.")
	}
	if verr := d.checkLinkPolicy(cs, linkCapSpawn, verb); verr != nil {
		return "", false, verr
	}
	if err := worktree.ValidCloneURL(url); err != nil {
		return "", false, invalidParam("repo_url", err.Error()+". Only https, ssh and git URLs are cloned.")
	}
	if verr := d.childWindowBound(cs, verb, cloneInto); verr != nil {
		return "", false, verr
	}
	if beforeClone != nil {
		if verr := beforeClone(); verr != nil {
			return "", false, verr
		}
	}
	dest, err := worktree.Clone(url, cloneInto)
	if err != nil {
		return "", false, verbErrParam(ErrVerbGitFailed, err.Error(), "repo_url", "git could not clone the repository. Nothing was left behind. A clone that needs a password fails here, since nothing can type one: use a URL whose key or token this machine already has.")
	}
	root, _, verr = repoRootParam(dest)
	return root, true, verr
}

func (d *Daemon) unlimited(cs *connState) bool {
	pa := d.paneAuthority(cs)
	return pa == nil || pa.grants.Has(GrantAdmin)
}

func (d *Daemon) boundRepo(cs *connState, verb, dir string) (string, *verbError) {
	if d.unlimited(cs) {
		root, _, verr := repoRootParam(dir)
		return root, verr
	}
	root, store, verr := repoRootParam(realPath(strings.TrimSpace(dir)))
	if verr != nil {
		return "", verr
	}
	root = realPath(root)
	if s := d.callerSession(cs); s != nil {
		if wt := s.Worktree(); wt != nil && wt.Managed && canonRoot(wt.RepoRoot) == root && pathUnder(realPath(store), root) {
			return root, nil
		}
	}
	for _, p := range []string{root, realPath(store)} {
		if verr := d.childWindowBound(cs, verb, p); verr != nil {
			return "", verr
		}
	}
	return root, nil
}

func reposRootParam(dir string) (string, *verbError) {
	dir = strings.TrimSpace(dir)
	if strings.HasPrefix(dir, "~/") || dir == "~" {
		dir = filepath.Join(userHome(), strings.TrimPrefix(dir, "~"))
	}
	if !filepath.IsAbs(dir) {
		return "", invalidParam("repos_root", "repos_root must be absolute, or start with ~/, since it is a directory on the machine this daemon runs on")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", invalidParam("repos_root", "repos_root "+echoName(dir)+" is not a directory on this machine")
	}
	return filepath.Clean(dir), nil
}

func userHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}
