// Package spawn is the new agent dialog of guios2: a task, the coding
// agent to run it, and where, in the folder of the session shown or in new
// git worktrees, one per attempt.
package spawn

import (
	"cmp"
	"context"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// MaxAttempts is the most attempts one start makes.
const MaxAttempts = 8

var common = []string{"claude-code", "codex", "gemini", "opencode"}

// Agent is a coding agent the dialog offers.
type Agent struct {
	// ID names it in the harness registry, Cmd is the program it runs.
	ID, Cmd   string
	Installed bool
}

// Info is what the dialog reads from the disk as it opens: the agents and
// the git state of the folder.
type Info struct {
	Agents                   []Agent
	Repo, Root, Head, Origin string
	Dirty                    int
	Branches                 []string
}

// Read reads the agents of the harness registry and the git state of
// folder. It runs git, so call it off the main thread.
func Read(folder string) Info {
	var info Info
	if reg, _ := harness.Load(harness.UserDir()); reg != nil {
		for _, id := range reg.IDs() {
			c := reg.Lookup(id).Command()
			_, err := exec.LookPath(c)
			info.Agents = append(info.Agents, Agent{ID: id, Cmd: c, Installed: err == nil})
		}
	}
	SortAgents(info.Agents)
	st, ok := gitstate.Read(folder)
	if !ok {
		return info
	}
	info.Repo, info.Root, info.Head = st.Repo, st.Root, st.Branch
	if st.Detached {
		info.Head = ""
	}
	if d, ok := gitstate.ReadDirty(st.Root); ok {
		info.Dirty = d.Staged + d.Modified + d.Untracked
	}
	info.Origin, _ = worktree.OriginURL(folder)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := childproc.Git(ctx, st.Root, "for-each-ref", "--sort=-committerdate", "--count=30",
		"--format=%(refname:short)", "refs/heads").Output()
	if err == nil {
		info.Branches = strings.Fields(string(out))
	}
	return info
}

// CanPlan tells whether the agent id has a permission mode that only plans.
func CanPlan(id string) bool {
	reg, _ := harness.Load(harness.UserDir())
	if reg == nil {
		return false
	}
	m := reg.Lookup(id)
	return m != nil && slices.Contains(m.Launch.Permissions, "plan")
}

// SortAgents puts the installed agents first, then the common ones.
func SortAgents(a []Agent) {
	rank := func(x Agent) int {
		switch {
		case x.Installed:
			return 0
		case slices.Contains(common, x.ID):
			return 1
		}
		return 2
	}
	order := func(x Agent) int {
		if i := slices.Index(common, x.ID); i >= 0 {
			return i
		}
		return len(common)
	}
	slices.SortStableFunc(a, func(x, y Agent) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(order(x), order(y)), cmp.Compare(x.Cmd, y.Cmd))
	})
}

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "to": true, "of": true, "and": true, "or": true, "for": true,
	"in": true, "on": true, "at": true, "with": true, "is": true, "are": true, "be": true, "it": true,
	"this": true, "that": true, "make": true, "please": true, "can": true, "you": true, "we": true, "i": true,
}

// TaskWords returns the first n words of a task that say what it is.
func TaskWords(task string, n int) []string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(task), func(r rune) bool {
		return r >= unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if stopWords[w] || len(w) > 20 {
			continue
		}
		words = append(words, w)
		if len(words) == n {
			break
		}
	}
	return words
}

// BranchName returns the branch a task suggests, "agent/" and three of its
// words, "" for a task with none.
func BranchName(task string) string {
	if w := TaskWords(task, 3); len(w) > 0 {
		return "agent/" + strings.Join(w, "-")
	}
	return ""
}

func shellWord(s string) string { return shquote.Quote(s) }
