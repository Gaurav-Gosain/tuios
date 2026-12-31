package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
	"github.com/spf13/cobra"
)

func newCheckpointCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "checkpoint",
		Short: "List, read and restore the checkpoints of an agent's turns",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newCheckpointListCommand(), newCheckpointDiffCommand(), newCheckpointRestoreCommand())
	return cmd
}

type checkpointFlags struct {
	session, window string
	json            bool
}

func (f *checkpointFlags) add(cmd *cobra.Command) {
	addSessionFlag(cmd, &f.session)
	addWindowFlag(cmd, &f.window)
	addJSONFlag(cmd, &f.json)
}

func callCheckpointVerb(f checkpointFlags, verb string, params map[string]any) (json.RawMessage, string, error) {
	host, sess, _, err := resolveTarget(f.session, f.window)
	if err != nil {
		return nil, "", err
	}
	if host != "" {
		return nil, "", &diagnosticError{
			What:  fmt.Sprintf("checkpoints work on this machine's sessions, and %s:%s is on %s.", host, sess, host),
			Cause: "checkpoints of a session on a linked machine are not supported yet.",
			Fix:   fmt.Sprintf("attach to %s and run 'tuios checkpoint' there.", host),
		}
	}
	t, err := dialTarget(f.session, f.window)
	if err != nil {
		return nil, "", err
	}
	defer t.Close()
	if params == nil {
		params = map[string]any{}
	}
	params["window"] = ""
	params = t.params(params)
	if t.window == "" {
		delete(params, "window")
	}
	raw, err := t.client.Call(verb, params)
	if err != nil {
		return nil, "", reportVerbError(t.explain(verb, err), f.json)
	}
	if f.json {
		return nil, "", printVerbResultOn(t, raw, true)
	}
	return raw, t.on(), nil
}

func checkpointN(arg string) (int, error) {
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 {
		return 0, errfmt.Errorf("%q is not a checkpoint number. Give a number from 1, as tuios checkpoint list shows it", arg)
	}
	return n, nil
}

func checkpointWhat(cp worktree.Checkpoint) string {
	switch {
	case cp.Kind == worktree.CheckpointSafety && cp.Label != "":
		return "safety: " + plainLine(cp.Label)
	case cp.Kind == worktree.CheckpointSafety:
		return "safety"
	case cp.Label != "":
		return plainLine(cp.Label)
	}
	return "-"
}

func newCheckpointListCommand() *cobra.Command {
	var f checkpointFlags
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the checkpoints of a pane, oldest first",
		Args:    cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, on, err := callCheckpointVerb(f, "list-checkpoints", nil)
			if err != nil || raw == nil {
				return err
			}
			var res struct {
				Session     string                `json:"session"`
				Window      string                `json:"window"`
				Worktree    string                `json:"worktree"`
				Enabled     bool                  `json:"enabled"`
				Keep        int                   `json:"keep"`
				ClosedDays  int                   `json:"closed_days"`
				ClosedLimit int                   `json:"closed_limit"`
				Checkpoints []worktree.Checkpoint `json:"checkpoints"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return errfmt.Errorf("failed to parse response: %w", err)
			}
			if res.ClosedDays > 0 {
				fmt.Fprintf(os.Stdout, "Each pane keeps %d %s. After panes close, the repository keeps their checkpoints for %d %s.", res.Keep, plural.Word(res.Keep, "checkpoint", "checkpoints"), res.ClosedDays, plural.Word(res.ClosedDays, "day", "days"))
				if res.ClosedDays > 7 {
					fmt.Fprintf(os.Stdout, " After 7 days, it keeps the newest %d.", res.ClosedLimit)
				}
				fmt.Fprintln(os.Stdout)
			}
			return printCheckpointList(os.Stdout, res.Session, res.Window, res.Worktree, on, res.Enabled, res.Checkpoints)
		},
	}
	f.add(cmd)
	return cmd
}

func printCheckpointList(w io.Writer, sess, window, root, on string, enabled bool, list []worktree.Checkpoint) error {
	fmt.Fprintf(w, "Checkpoints of %s, pane %s%s, in %s: %d\n", plainLine(sess), shortWindowID(window), on, plainLine(root), len(list))
	if !enabled {
		fmt.Fprintln(w, "Checkpoints are off. Set agents.checkpoints.enabled = true in config.toml to take them.")
	}
	if len(list) == 0 {
		_, err := fmt.Fprintln(w, "No checkpoints yet. One is taken when the agent finishes a turn that changed a file.")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "N\tTURN\tSTATE\tTAKEN\tCOMMIT\tLABEL")
	for _, cp := range list {
		taken := "-"
		if cp.At != 0 {
			taken = time.Unix(0, cp.At).Local().Format("15:04:05")
		}
		state := plainLine(cp.State)
		if state == "" {
			state = "-"
		}
		commit := cp.Commit
		if len(commit) > 7 {
			commit = commit[:7]
		}
		fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\t%s\n", cp.N, cp.Turn, state, taken, commit, checkpointWhat(cp))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, cp := range list {
		if cp.SkippedCount == 0 && len(cp.Skipped) == 0 {
			continue
		}
		n := max(cp.SkippedCount, len(cp.Skipped))
		names := make([]string, len(cp.Skipped))
		for i, p := range cp.Skipped {
			names[i] = plainLine(p)
		}
		more := ""
		if n > len(names) {
			more = fmt.Sprintf(", and %d more", n-len(names))
		}
		fmt.Fprintf(w, "Checkpoint %d left out %d untracked %s over agents.checkpoints.max_untracked_mb: %s%s\n",
			cp.N, n, plural.Word(n, "file", "files"), strings.Join(names, ", "), more)
	}
	return nil
}

func newCheckpointDiffCommand() *cobra.Command {
	var f checkpointFlags
	var paths []string
	var stat bool
	var context int
	cmd := &cobra.Command{
		Use:   "diff [N]",
		Short: "Show what one turn changed",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			params := map[string]any{"context": context}
			if len(args) == 1 {
				n, err := checkpointN(args[0])
				if err != nil {
					return err
				}
				params["n"] = n
			}
			if context < 0 || context > 20 {
				return errors.New("--context is 0 to 20 lines")
			}
			if len(paths) > 0 {
				params["paths"] = paths
			}
			raw, on, err := callCheckpointVerb(f, "checkpoint-diff", params)
			if err != nil || raw == nil {
				return err
			}
			var res struct {
				Session    string              `json:"session"`
				Window     string              `json:"window"`
				Checkpoint worktree.Checkpoint `json:"checkpoint"`
				Base       string              `json:"base"`
				Files      []review.File       `json:"files"`
				Totals     review.Totals       `json:"totals"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return errfmt.Errorf("failed to parse response: %w", err)
			}
			fmt.Printf("Checkpoint %d of %s, pane %s%s, against %s: %d %s, +%d -%d\n",
				res.Checkpoint.N, plainLine(res.Session), shortWindowID(res.Window), on, plainLine(res.Base),
				res.Totals.Files, plural.Word(res.Totals.Files, "file", "files"), res.Totals.Added, res.Totals.Removed)
			if what := checkpointWhat(res.Checkpoint); what != "-" {
				fmt.Printf("Label: %s\n", what)
			}
			return printDiffFiles(os.Stdout, res.Files, nil, stat)
		},
	}
	f.add(cmd)
	cmd.Flags().StringArrayVar(&paths, "path", nil, "Only this path, relative to the repository root. Repeatable")
	cmd.Flags().BoolVar(&stat, "stat", false, "List the changed files with their counts, without the diff")
	cmd.Flags().IntVar(&context, "context", 3, "Lines of context around each change, 0 to 20")
	return cmd
}

func newCheckpointRestoreCommand() *cobra.Command {
	var f checkpointFlags
	var force bool
	cmd := &cobra.Command{
		Use:   "restore N",
		Short: "Put a pane's work tree back to a checkpoint",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			n, err := checkpointN(args[0])
			if err != nil {
				return err
			}
			params := map[string]any{"n": n}
			if force {
				params["force"] = true
			}
			raw, on, err := callCheckpointVerb(f, "restore-checkpoint", params)
			if err != nil || raw == nil {
				return err
			}
			var res struct {
				Session  string              `json:"session"`
				Window   string              `json:"window"`
				Restored worktree.Checkpoint `json:"restored"`
				Safety   worktree.Checkpoint `json:"safety"`
				Written  []string            `json:"written"`
				Removed  []string            `json:"removed"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return errfmt.Errorf("failed to parse response: %w", err)
			}
			fmt.Printf("Restored checkpoint %d in %s, pane %s%s: %d %s written, %d removed.\n",
				res.Restored.N, plainLine(res.Session), shortWindowID(res.Window), on,
				len(res.Written), plural.Word(len(res.Written), "file", "files"), len(res.Removed))
			fmt.Printf("Checkpoint %d holds the work tree as it was before. To undo, run: tuios checkpoint restore -s %s -w %s %d\n",
				res.Safety.N, plainLine(res.Session), shortWindowID(res.Window), res.Safety.N)
			return nil
		},
	}
	f.add(cmd)
	cmd.Flags().BoolVar(&force, "force", false, "Restore while the agent is working or waiting on a prompt")
	return cmd
}
