package worktree

import (
	"cmp"
	"context"
	"strings"
	"sync"
	"unique"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	checkpointReadBatch = 512
	checkpointNotesMax  = 1 << 16
)

type checkpointNote struct {
	at   int64
	root unique.Handle[string]
	turn bool
}

// CheckpointIndex finds the checkpoints of one work tree among those of a
// whole repository. A commit never changes, so the index reads each checkpoint
// once and remembers which work tree it is of. git lists the refs and the
// archive on each call, so a checkpoint that another process saved, moved or
// removed counts at once. The zero value is ready, and it is safe for
// concurrent use.
type CheckpointIndex struct {
	mu    sync.Mutex
	notes map[string]checkpointNote
}

// Turns returns the newest checkpoints of finished turns, at most limit of
// them, whose work tree match accepts. The order is that of ListCheckpoints.
// dir is any checkout of the repository. A call that ends early keeps what it
// read, so the next one goes on from there.
func (x *CheckpointIndex) Turns(ctx context.Context, dir string, match func(root string) bool, limit int) ([]Checkpoint, error) {
	list, err := x.list(ctx, dir)
	if err != nil {
		return nil, err
	}
	asked := map[string]bool{}
	list = sortx.DeleteFunc(list, func(cp Checkpoint) bool {
		if cp.Kind != CheckpointTurn {
			return true
		}
		mine, ok := asked[cp.Worktree]
		if !ok {
			mine = match(cp.Worktree)
			asked[cp.Worktree] = mine
		}
		return !mine
	})
	sortx.SortFunc(list, func(a, b Checkpoint) int {
		return cmp.Or(cmp.Compare(a.At, b.At), compareCheckpoints(a, b))
	})
	list = list[max(0, len(list)-limit):]
	sortx.SortFunc(list, compareCheckpoints)
	got, err := readCheckpointCommits(ctx, dir, anyRefs(list), false)
	if err != nil {
		return nil, err
	}
	for i, cp := range list {
		for _, full := range got {
			if full.Commit == cp.Commit {
				full.N, full.Ref, full.Pane = cp.N, cp.Ref, cp.Pane
				list[i] = full
			}
		}
	}
	return list, nil
}

// Warm reads what a later call needs. A call that ends early keeps its part.
func (x *CheckpointIndex) Warm(ctx context.Context, dir string) error {
	_, err := x.list(ctx, dir)
	return err
}

// DeleteOf removes every checkpoint taken from the work tree at root, for any
// pane: what a removed worktree leaves behind. dir is any checkout of the
// repository that is still there.
func (x *CheckpointIndex) DeleteOf(ctx context.Context, dir, root string) (int, error) {
	list, err := x.list(ctx, dir)
	if err != nil {
		return 0, err
	}
	list = sortx.DeleteFunc(list, func(cp Checkpoint) bool { return cp.Worktree != root })
	return len(list), DeleteCheckpoints(ctx, dir, list)
}

func (x *CheckpointIndex) list(ctx context.Context, dir string) ([]Checkpoint, error) {
	list, err := checkpointNames(ctx, dir, CheckpointRefPrefix)
	if err != nil {
		return nil, err
	}
	list, err = includeArchived(ctx, dir, "", list, func(refs map[string]string) ([]Checkpoint, error) {
		var names []Checkpoint
		for commit, ref := range refs {
			pane, _, _ := checkpointKey(ref)
			names = append(names, Checkpoint{Commit: commit, Pane: pane})
		}
		return names, nil
	})
	if err != nil {
		return nil, err
	}
	return list, x.learn(ctx, dir, list)
}

func checkpointNames(ctx context.Context, dir, prefix string) ([]Checkpoint, error) {
	out, err := runCtx(ctx, dir, nil, "for-each-ref", "--format=%(objectname) %(refname) %(symref)", prefix)
	if err != nil {
		return nil, err
	}
	var list []Checkpoint
	for line := range strings.SplitSeq(out, "\n") {
		commit, ref, _ := strings.Cut(line, " ")
		ref = strings.TrimSuffix(ref, " ")
		if pane, n, ok := checkpointKey(ref); ok {
			list = append(list, Checkpoint{N: n, Ref: ref, Commit: commit, Pane: pane})
		}
	}
	return list, nil
}

func (x *CheckpointIndex) learn(ctx context.Context, dir string, list []Checkpoint) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.notes == nil || len(x.notes) > max(checkpointNotesMax, 2*len(list)) {
		x.notes = map[string]checkpointNote{}
	}
	for {
		var unknown []Checkpoint
		for i := range list {
			cp := &list[i]
			note, ok := x.notes[cp.Commit]
			if !ok {
				unknown = append(unknown, *cp)
				if len(unknown) == checkpointReadBatch {
					break
				}
				continue
			}
			cp.At = note.at
			if note.turn {
				cp.Kind = CheckpointTurn
			}
			if note.root != (unique.Handle[string]{}) {
				cp.Worktree = note.root.Value()
			}
		}
		if len(unknown) == 0 {
			return nil
		}
		x.mu.Unlock()
		refs := anyRefs(unknown)
		got, err := readCheckpointCommits(ctx, dir, refs, false)
		x.mu.Lock()
		if err != nil {
			return err
		}
		for commit := range refs {
			x.notes[strings.Clone(commit)] = checkpointNote{}
		}
		for _, cp := range got {
			x.notes[strings.Clone(cp.Commit)] = checkpointNote{cp.At, unique.Make(cp.Worktree), cp.Kind == CheckpointTurn}
		}
	}
}

func anyRefs(list []Checkpoint) map[string]string {
	refs := make(map[string]string, len(list))
	for _, cp := range list {
		refs[cp.Commit] = CheckpointRefPrefix + cp.Pane + "/1"
	}
	return refs
}
