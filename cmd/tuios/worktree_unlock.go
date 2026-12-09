package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

func newWorktreeUnlockCommand() *cobra.Command {
	var force, yes, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "unlock <session>",
		Short: "Unlock a worktree that git worktree lock holds",
		Long: `Unlock a worktree session's worktree with git worktree unlock.

Agents lock the worktrees they make, and an agent that ends can leave the
lock. 'tuios worktree ls' shows each lock in the LOCK column. A stale lock
names a process that is gone, or names no process while no pane of the
session works in the worktree.

The command asks before it unlocks. --yes unlocks without the question.
A lock that a live process holds is refused unless you add --force.

HOST:SESSION unlocks a worktree session on another machine.`,
		Example: `  tuios worktree unlock api-feat-retry
  tuios worktree unlock api-feat-retry --yes
  tuios worktree unlock api-feat-retry --force`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeWorktreeSessions,
		RunE: func(_ *cobra.Command, args []string) error {
			return runWorktreeUnlock(args[0], force, yes, jsonOutput)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Unlock a lock that a live process holds")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Unlock without a question")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runWorktreeUnlock(target string, force, yes, jsonOutput bool) error {
	host, name := splitHostSession(target)
	t, err := dialHost(host)
	if err != nil {
		return err
	}
	defer t.Close()
	raw, err := t.client.CallWithTimeout("list-worktrees", map[string]any{"session": name}, 60*time.Second)
	if err != nil {
		return reportVerbError(t.explain("list-worktrees", err), jsonOutput)
	}
	var list struct {
		Worktrees []worktreeRow `json:"worktrees"`
	}
	if err := jsonx.Unmarshal(raw, &list); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if len(list.Worktrees) == 1 && list.Worktrees[0].Locked {
		row := list.Worktrees[0]
		if !row.LockStale && !force {
			return &diagnosticError{
				What:  fmt.Sprintf("A live process holds the lock of worktree session %s: %s.", name, liveHolder(row.LockReason)),
				Cause: "the lock says: " + plainLine(row.LockReason) + ".",
				Fix:   "run the command again with --force to unlock it anyway. Nothing was changed.",
			}
		}
		if !yes {
			question := fmt.Sprintf("Unlock the worktree of %s? The lock is stale. [y/N] ", name)
			if !row.LockStale {
				question = fmt.Sprintf("A live process holds the lock of %s. Unlock it anyway? [y/N] ", name)
			}
			if err := confirmUnlock(question); err != nil {
				return err
			}
		}
	}
	raw, err = t.client.CallWithTimeout("unlock-worktree", map[string]any{"session": name, "force": force}, 60*time.Second)
	if err != nil {
		return reportVerbError(t.explain("unlock-worktree", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res struct {
		Path   string `json:"path"`
		Reason string `json:"reason"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	fmt.Printf("Unlocked worktree %s.\n", res.Path)
	if res.Reason != "" {
		fmt.Printf("The lock said: %s.\n", plainLine(res.Reason))
	}
	return nil
}

func liveHolder(reason string) string {
	if pid := worktree.LockPID(reason); pid > 0 {
		return fmt.Sprintf("process %d still runs", pid)
	}
	return "a pane of the session works in the worktree"
}

func confirmUnlock(question string) error {
	if !syncIsTTY(syncOptions{}) {
		return &diagnosticError{
			What: "An unlock needs your agreement, and there is no terminal to ask on.",
			Fix:  "add --yes to unlock without a question, or run the command in a terminal. Nothing was changed.",
		}
	}
	fmt.Print(question)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return errfmt.Errorf("the worktree is still locked and nothing was changed")
}
