package review

import (
	"context"
	"fmt"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// CommitPreview lists the files in the next commit, relative to HEAD.
type CommitPreview struct {
	Staged bool   `json:"staged"`
	Other  int    `json:"other"`
	Tree   string `json:"tree"`
	Files  []File `json:"files"`
}

// PreviewCommit reads the staged tree first, including staged changes that
// the working copy reverses. Only an empty index needs a working snapshot.
func PreviewCommit(ctx context.Context, dir string) (*CommitPreview, error) {
	p := &CommitPreview{}
	var base Base
	var err error
	if gitstate.Find(dir).JJ {
		base, err = ResolveBase(ctx, dir, "", "", true)
		if err != nil {
			return nil, err
		}
	} else {
		opt, err := IndexOptions(ctx, dir, IndexStaged)
		if err != nil {
			return nil, err
		}
		base = opt.Base
		p.Staged = opt.Tree != base.SHA
		if p.Staged {
			p.Tree = opt.Tree
		}
	}
	if !p.Staged {
		p.Tree, _, err = worktree.SnapshotTree(ctx, dir, 0)
		if err != nil {
			return nil, err
		}
	}
	raw, err := git(ctx, dir, nil, "-c", bigFileThreshold, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-relative", "--ignore-submodules=none", "-M", "--raw", "--no-abbrev", "--numstat", "-z", base.SHA, p.Tree, "--")
	if err != nil {
		return nil, err
	}
	p.Files, err = ParseRawNumstat(raw)
	if err != nil {
		return nil, err
	}
	if p.Staged {
		n, err := worktree.ChangesCtx(ctx, dir)
		if err != nil {
			return nil, err
		}
		p.Other = max(0, n-len(p.Files))
	}
	return p, nil
}

// CommitStatus is the part of ship-status that clients check before committing.
type CommitStatus struct {
	SupportsStaged bool           `json:"supports_staged"`
	Preview        *CommitPreview `json:"preview"`
}

// Check rejects an older daemon or a changed commit selection.
func (s CommitStatus) Check(previous *CommitPreview) error {
	if !s.SupportsStaged || s.Preview == nil || s.Preview.Tree == "" {
		return errfmt.Errorf("the daemon cannot preview staged changes. Update the tuios daemon and try again")
	}
	if previous != nil && (previous.Staged != s.Preview.Staged || previous.Tree != s.Preview.Tree) {
		return errfmt.Errorf("the changes differ from the preview. Open the preview again")
	}
	return nil
}

// Summary describes which changes the commit includes.
func (p *CommitPreview) Summary() string {
	n := len(p.Files)
	if n == 0 {
		return "No changes to commit."
	}
	if !p.Staged {
		return "Commits all changes."
	}
	text := fmt.Sprintf("Commits the %d staged %s.", n, plural.Word(n, "file", "files"))
	if p.Other == 1 {
		return text + " 1 other file stays as it is."
	}
	if p.Other > 1 {
		return text + fmt.Sprintf(" %d other files stay as they are.", p.Other)
	}
	return text
}
