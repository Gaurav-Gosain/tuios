package worktree

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

// Lock is what git worktree lock left on a linked worktree. Agents lock the
// worktrees they make so git worktree prune leaves them alone, and an agent
// that ends without unlocking leaves the lock behind.
type Lock struct {
	// Locked is true while the worktree's gitdir holds a "locked" file.
	Locked bool
	// Reason is the text of that file, empty when the lock gave none.
	Reason string
	// PID is the process the reason names, as Claude Code writes it
	// ("claude agent NAME (pid 1234)"), 0 when it names none.
	PID int
}

// LockOf reads the lock of the linked worktree whose root is path. It reads
// files and never runs git, because the daemon asks on every listing. A main
// checkout or a directory outside git reads as unlocked.
func LockOf(path string) Lock {
	gitdir, commonDir, _, found := gitstate.Locate(path)
	if !found || gitdir == commonDir {
		return Lock{}
	}
	data, err := gitstate.ReadSmall(filepath.Join(gitdir, "locked"))
	if err != nil {
		return Lock{}
	}
	reason := strings.TrimSpace(string(data))
	return Lock{Locked: true, Reason: reason, PID: LockPID(reason)}
}

var lockPIDRe = lazyre.New(`(?i)\bpid[\s:=]*(\d+)`)

// LockPID returns the process a lock reason names, 0 for none.
func LockPID(reason string) int {
	m := lockPIDRe().FindStringSubmatch(reason)
	if m == nil {
		return 0
	}
	pid, err := strconv.Atoi(m[1])
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

// ProcessAlive reports whether a process with this pid runs on this machine.
// Where it cannot tell, it answers true, so a lock is never called stale on a
// guess.
func ProcessAlive(pid int) bool {
	return pid > 0 && processAlive(pid)
}

// Unlock runs git worktree unlock on the linked worktree at path.
func Unlock(repoRoot, path string) error {
	_, err := run(repoRoot, "worktree", "unlock", path)
	return err
}
