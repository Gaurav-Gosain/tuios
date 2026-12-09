package session

import (
	"encoding/json"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// Error codes unlock-worktree raises.
const (
	// ErrVerbWorktreeNotLocked reports an unlock of a worktree git does not
	// hold locked. Nothing was changed.
	ErrVerbWorktreeNotLocked = "worktree_not_locked"
	// ErrVerbWorktreeLockLive reports an unlock refused because a live
	// process holds the lock and the caller did not pass force. Nothing was
	// changed.
	ErrVerbWorktreeLockLive = "worktree_lock_live"
)

func (d *Daemon) verbUnlockWorktree(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Force   bool   `json:"force"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Session == "" {
		return nil, hintedVerbError(ErrVerbInvalidParams,
			"session is required (unlock-worktree never guesses which worktree to unlock)",
			&VerbHint{Param: "session", Command: "tuios worktree ls", Available: d.worktreeSessionNames()})
	}
	sess, info, verr := d.worktreeTarget(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	wt := sess.worktreeListing()
	if wt == nil || !wt.Locked {
		return nil, hintedVerbError(ErrVerbWorktreeNotLocked, "the worktree of session "+sess.Name()+" is not locked", &VerbHint{
			Param:   "session",
			Command: "tuios worktree ls",
		})
	}
	if !wt.LockStale && !p.Force {
		return nil, hintedVerbError(ErrVerbWorktreeLockLive, "a live process holds the lock of session "+sess.Name()+": "+lockHolder(wt), &VerbHint{
			Param:  "force",
			Detail: "Nothing was unlocked. Pass force to unlock it anyway. The process can then lose the worktree to git worktree prune.",
		})
	}
	if err := worktree.Unlock(info.RepoRoot, info.Path); err != nil {
		return nil, hintedVerbError(ErrVerbGitFailed, err.Error(), nil)
	}
	d.wakes.sessionsChanged()
	return map[string]any{
		"type":    "worktree_unlocked",
		"session": sess.Name(),
		"branch":  info.Branch,
		"path":    info.Path,
		"reason":  wt.LockReason,
		"stale":   wt.LockStale,
	}, nil
}

func lockHolder(wt *WorktreeInfo) string {
	if pid := worktree.LockPID(wt.LockReason); pid > 0 {
		return "process " + strconv.Itoa(pid) + " still runs"
	}
	return "a pane of the session works in the worktree"
}
