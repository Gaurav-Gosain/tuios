package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/ghpr"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
	"github.com/spf13/cobra"
)

type worktreeRow struct {
	Session      string                 `json:"session"`
	Repo         string                 `json:"repo"`
	RepoRoot     string                 `json:"repo_root"`
	Branch       string                 `json:"branch"`
	Path         string                 `json:"path"`
	Base         string                 `json:"base"`
	Group        string                 `json:"group"`
	FanID        string                 `json:"fan_id"`
	Main         bool                   `json:"main"`
	Managed      bool                   `json:"managed"`
	Gone         bool                   `json:"gone"`
	Locked       bool                   `json:"locked,omitempty"`
	LockReason   string                 `json:"lock_reason,omitempty"`
	LockStale    bool                   `json:"lock_stale,omitempty"`
	State        string                 `json:"state"`
	Harness      string                 `json:"harness"`
	Windows      int                    `json:"windows"`
	Attached     bool                   `json:"attached"`
	PromptStatus string                 `json:"prompt_status"`
	PromptNote   string                 `json:"prompt_note"`
	ReadyBy      string                 `json:"prompt_ready_by"`
	Agent        string                 `json:"agent"`
	Changes      *int                   `json:"changes"`
	Ahead        *int                   `json:"ahead"`
	Merged       bool                   `json:"merged"`
	MergedInto   string                 `json:"merged_into,omitempty"`
	PR           *ghpr.PR               `json:"pr,omitempty"`
	Setup        *session.WorktreeSetup `json:"setup,omitempty"`
}

type setupFlags struct {
	command string
	async   bool
	set     func(name string) bool
}

func (f *setupFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.command, "setup", "", "Run this shell command in each new worktree before the agent starts. An empty value runs none (default: [worktree] setup)")
	cmd.Flags().BoolVar(&f.async, "setup-async", false, "Start the agent at once while the setup runs (default: [worktree] setup_async)")
	f.set = func(name string) bool { return cmd.Flags().Changed(name) }
}

func (f *setupFlags) params(params map[string]any) {
	if f.set == nil {
		return
	}
	if f.set("setup") {
		params["setup"] = f.command
	}
	if f.set("setup-async") {
		params["setup_async"] = f.async
	}
}

func newWorktreeCommand() *cobra.Command {
	worktreeCmd := &cobra.Command{
		Use:   "worktree",
		Short: "Work in git worktrees, one session per worktree",
	}

	var newRepo, newBase, newName, newAgent, newHost, newPrompt string
	var newDetach, newJSON, newClone bool
	var newSetup setupFlags
	newCmd := &cobra.Command{
		Use:   "new <branch>",
		Short: "Create a worktree and a session in it",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runWorktreeNew(args[0], newRepo, newBase, newName, newAgent, newHost, newPrompt, newClone, newDetach, newJSON, &newSetup)
		},
	}
	newCmd.Flags().StringVar(&newRepo, "repo", "", "A directory inside the repository (default: the current directory)")
	newCmd.Flags().StringVar(&newBase, "base", "", "Ref a new branch starts from (default: HEAD)")
	newCmd.Flags().StringVar(&newName, "name", "", "Session name (default: <repo>-<branch>)")
	newCmd.Flags().StringVar(&newAgent, "agent", "", "Start this agent CLI in the session instead of a shell")
	newCmd.Flags().StringVar(&newPrompt, "prompt", "", "With --agent, a first prompt, typed once the agent is ready")
	newCmd.Flags().BoolVarP(&newDetach, "detach", "d", false, "Create the session headless without attaching a client")
	addJSONFlag(newCmd, &newJSON)
	newCmd.Flags().StringVar(&newHost, "host", "", "Make the worktree on this machine from the [hosts] table")
	newCmd.Flags().BoolVar(&newClone, "clone", false, "With --host, clone the repository there when the host has no checkout")
	newSetup.add(newCmd)
	_ = newCmd.RegisterFlagCompletionFunc("host", completeConfiguredHosts)

	var lsRepo, lsGroup, lsHost string
	var lsJSON, lsFast bool
	lsCmd := &cobra.Command{
		Use:   "ls",
		Short: "List worktree sessions",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runWorktreeList(lsHost, lsRepo, lsGroup, lsJSON, !lsFast)
		},
	}
	lsCmd.Flags().StringVar(&lsRepo, "repo", "", "Only worktrees of this repository, by name")
	lsCmd.Flags().StringVar(&lsGroup, "group", "", "Only the sessions of one fan-out, by its branch stem")
	addJSONFlag(lsCmd, &lsJSON)
	lsCmd.Flags().BoolVar(&lsFast, "fast", false, "Skip the git walk behind the change columns, which is the slow part of the listing")
	lsCmd.Flags().StringVar(&lsHost, "host", "", "List the worktree sessions on this machine from the [hosts] table")
	_ = lsCmd.RegisterFlagCompletionFunc("host", completeConfiguredHosts)

	var rmStash, rmForce, rmKeepSession, rmJSON bool
	rmCmd := &cobra.Command{
		Use:               "rm <session>",
		Short:             "Remove a worktree and kill its session",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeWorktreeSessions,
		RunE: func(_ *cobra.Command, args []string) error {
			return runWorktreeRemove(args[0], rmStash, rmForce, rmKeepSession, rmJSON)
		},
	}
	rmCmd.Flags().BoolVar(&rmStash, "stash", false, "Keep uncommitted changes in git stash before removing")
	rmCmd.Flags().BoolVar(&rmForce, "force", false, "Discard uncommitted changes")
	rmCmd.Flags().BoolVar(&rmKeepSession, "keep-session", false, "Leave the session running after the worktree is removed")
	addJSONFlag(rmCmd, &rmJSON)

	var diffStat bool
	diffCmd := &cobra.Command{
		Use:               "diff <session>",
		Short:             "Show what a worktree session changed",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeWorktreeSessions,
		RunE: func(_ *cobra.Command, args []string) error {
			return runWorktreeDiff(args[0], diffStat)
		},
	}
	diffCmd.Flags().BoolVar(&diffStat, "stat", false, "Show the summary form of the diff")

	var pullRepo, pullBranch, pullName string
	var pullDetach, pullJSON bool
	pullCmd := &cobra.Command{
		Use:   "pull <host:session>",
		Short: "Bring a worktree session's work from another machine into a worktree here",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runWorktreePull(args[0], pullRepo, pullBranch, pullName, pullDetach, pullJSON)
		},
	}
	pullCmd.Flags().StringVar(&pullRepo, "repo", "", "A directory inside the repository to pull into (default: the current directory)")
	pullCmd.Flags().StringVar(&pullBranch, "branch", "", "Name of the branch here (default: the branch's name there)")
	pullCmd.Flags().StringVar(&pullName, "name", "", "Session name (default: <repo>-<branch>)")
	pullCmd.Flags().BoolVarP(&pullDetach, "detach", "d", false, "Create the session headless without attaching a client")
	addJSONFlag(pullCmd, &pullJSON)

	worktreeCmd.AddCommand(newCmd, lsCmd, rmCmd, newWorktreeUnlockCommand(), diffCmd, pullCmd)
	return worktreeCmd
}

func newFanCommand() *cobra.Command {
	var fanAgents, fanEnv, fanPrompts, fanGrants []string
	var fanRepo, fanBase, fanName, fanHost, fanJoin, fanTask, fanTaskSession string
	var fanWait, fanJSON, fanClone, fanLowMemory bool
	var fanSetup setupFlags
	fanCmd := &cobra.Command{
		Use:   "fan <count> <prompt>",
		Short: "Fan a prompt out across several agents, each in its own worktree",
		Args:  cobra.RangeArgs(0, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			count, prompt := 0, ""
			switch {
			case len(fanPrompts) > 0 && len(args) == 2:
				return errfmt.Errorf("--prompt gives each session its own prompt, so the command takes no prompt argument")
			case len(fanPrompts) == 0 && len(args) != 2:
				return errfmt.Errorf("fan takes a count and a prompt, or --prompt once per session")
			case len(args) == 2:
				prompt = args[1]
			}
			if len(args) > 0 {
				n, err := strconv.Atoi(args[0])
				if err != nil {
					return errfmt.Errorf("count must be a number, got %q", args[0])
				}
				count = n
			}
			env, err := fanCallerEnv(fanEnv, os.Getenv, os.Environ())
			if err != nil {
				return err
			}
			if fanTask != "" && fanHost != "" && fanHost != "local" {
				return errfmt.Errorf("--task names a card of a session on this machine, and --host runs the fan on %s. Leave --task out, or run the fan here", fanHost)
			}
			return runFan(fanOptions{
				host: fanHost, count: count, agents: fanAgents, prompt: prompt, prompts: fanPrompts, env: env,
				explicitEnv: len(fanEnv) > 0, repo: fanRepo, base: fanBase, name: fanName, join: fanJoin, clone: fanClone,
				grants: fanGrants, task: fanTask, taskSession: fanTaskSession, setup: &fanSetup, lowMemory: fanLowMemory,
			}, fanWait, fanJSON)
		},
	}
	fanCmd.Flags().StringSliceVar(&fanAgents, "agent", nil, "The agent to run, as you would type it, arguments included: claude, \"codex --model o5\". Several, comma-separated or repeated, are cycled across the sessions (required)")
	fanCmd.Flags().StringArrayVar(&fanEnv, "env", nil, "Pass a variable to every agent: NAME for your own value, NAME=VALUE to set one. Repeatable. PATH is always sent")
	fanCmd.Flags().StringArrayVar(&fanPrompts, "prompt", nil, "One session's prompt. Repeat it once per session instead of giving one prompt for all")
	fanCmd.Flags().BoolVar(&fanLowMemory, "low-memory", false, lowMemoryHelp)
	fanCmd.Flags().StringVar(&fanRepo, "repo", "", "A directory inside the repository (default: the current directory)")
	fanCmd.Flags().StringVar(&fanBase, "base", "", "Ref every branch starts from (default: HEAD)")
	fanCmd.Flags().StringVar(&fanName, "name", "", "Branch stem (default: fan/ and the first words of the prompt)")
	fanCmd.Flags().StringVar(&fanJoin, "join", "", "Add the attempts to the fan of this session instead of starting a new fan")
	fanCmd.Flags().StringVar(&fanTask, "task", "", "The task card the fan works on, such as t3")
	fanCmd.Flags().StringVar(&fanTaskSession, "task-session", "", "The session of --task (default: this pane's session, else the most recently active)")
	fanCmd.Flags().BoolVar(&fanWait, "wait", false, "Return only when every prompt is sent or given up on")
	addJSONFlag(fanCmd, &fanJSON)
	fanCmd.Flags().StringVar(&fanHost, "host", "", "Run the fan-out on this machine from the [hosts] table, or any for the machine with the most room (place-agent)")
	fanCmd.Flags().BoolVar(&fanClone, "clone", false, "With --host, clone the repository there when the host has no checkout")
	fanCmd.Flags().StringSliceVar(&fanGrants, "grants", nil, "What every agent may do through tuios, comma separated: read, write, mail, fan, files, task, respond, admin, or none (default: [agents.permissions], or the calling pane's own)")
	_ = fanCmd.RegisterFlagCompletionFunc("host", completeConfiguredHosts)
	_ = fanCmd.RegisterFlagCompletionFunc("grants", completeGrantNames)
	fanSetup.add(fanCmd)
	_ = fanCmd.MarkFlagRequired("agent")

	var keepStash, keepForce, keepJSON, keepMerge, keepSquash, keepFFOnly bool
	var keepInto string
	keepCmd := &cobra.Command{
		Use:               "keep <session>",
		Short:             "Keep one session of a fan-out and remove the others",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeWorktreeSessions,
		RunE: func(_ *cobra.Command, args []string) error {
			mode, err := mergeMode(keepSquash, keepFFOnly)
			if err != nil {
				return err
			}
			if !keepMerge && (mode != "" || keepInto != "") {
				return errors.New("--squash, --ff-only and --into apply only with --merge. Add --merge")
			}
			return runFanKeep(args[0], keepStash, keepForce, keepJSON, fanKeepMerge{on: keepMerge, mode: mode, into: keepInto})
		},
	}
	keepCmd.Flags().BoolVar(&keepStash, "stash", false, "Keep every sibling's uncommitted changes in git stash before removing it")
	keepCmd.Flags().BoolVar(&keepForce, "force", false, "Discard every sibling's uncommitted changes")
	addJSONFlag(keepCmd, &keepJSON)
	keepCmd.Flags().BoolVar(&keepMerge, "merge", false, "First merge the kept session's branch into its base in the main checkout")
	keepCmd.Flags().BoolVar(&keepSquash, "squash", false, "With --merge: make one commit with the branch's change")
	keepCmd.Flags().BoolVar(&keepFFOnly, "ff-only", false, "With --merge: only fast-forward")
	keepCmd.Flags().StringVar(&keepInto, "into", "", "With --merge: the branch to merge into (default: the base the session was made from)")

	fanCmd.AddCommand(keepCmd, newFanCompareCommand(), newFanDiffCommand(), newFanVerifyCommand(), newFanVerdictCommand())
	return fanCmd
}

func repoArg(repo string) (string, error) {
	if repo != "" {
		return repo, nil
	}
	return os.Getwd()
}

func resolveAgentCommand(agent string) (string, error) {
	reg, _ := harness.Load(harness.UserDir())
	_, command, ok := reg.Resolve(agent)
	if !ok {
		return "", &diagnosticError{
			What:  fmt.Sprintf("%q is not an agent tuios recognises.", agent),
			Cause: "the name matches no harness manifest.",
			Fix:   "name one of: " + strings.Join(reg.IDs(), ", ") + ".",
		}
	}
	return command, nil
}

func runWorktreeNew(branch, repo, base, name, agent, host, prompt string, clone, detach, jsonOutput bool, setup *setupFlags) error {
	if prompt != "" && agent == "" {
		return reportVerbError(errors.New("--prompt is typed into the agent, and no agent was named. Pass --agent, such as --agent claude"), jsonOutput)
	}
	if err := ensureDaemon(); err != nil {
		return err
	}
	params, err := repoParams(host, repo, clone)
	if err != nil {
		return err
	}
	params["branch"] = branch
	if base != "" {
		params["base"] = base
	}
	if name != "" {
		params["name"] = name
	}
	if agent != "" {
		command, err := resolveAgentCommand(agent)
		if err != nil {
			return err
		}
		params["command"] = []string{command}
	}
	if prompt != "" {
		params["prompt"] = prompt
	}
	setup.params(params)

	t, err := dialHost(host)
	if err != nil {
		return err
	}
	raw, err := t.client.CallWithTimeout("new-worktree", params, 5*time.Minute)
	t.Close()
	if err != nil {
		return reportVerbError(explainHostedVerb(t, "new-worktree", err), jsonOutput)
	}
	var res struct {
		Session       string                 `json:"session"`
		Branch        string                 `json:"branch"`
		Path          string                 `json:"path"`
		RepoRoot      string                 `json:"repo_root"`
		CreatedBranch bool                   `json:"created_branch"`
		Cloned        bool                   `json:"cloned"`
		Warning       string                 `json:"warning"`
		HookError     string                 `json:"hook_error"`
		Setup         *session.WorktreeSetup `json:"setup"`
		SetupError    string                 `json:"setup_error"`
		PromptStatus  string                 `json:"prompt_status"`
		PromptNote    string                 `json:"prompt_note"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	promptFailed := res.PromptStatus != "" && res.PromptStatus != "sent" && res.PromptStatus != "pending"
	if jsonOutput {
		if err := printVerbResultOn(t, raw, true); err != nil {
			return err
		}
		if promptFailed {
			return &statusError{code: 1}
		}
		return nil
	}
	if res.Cloned {
		fmt.Printf("Cloned the repository to %s%s.\n", res.RepoRoot, t.on())
	}
	verb := "Checked out"
	if res.CreatedBranch {
		verb = "Created"
	}
	fmt.Printf("%s branch %s in %s%s.\n", verb, res.Branch, res.Path, t.on())
	fmt.Printf("Created session '%s'%s.\n", res.Session, t.on())
	if res.Warning != "" {
		fmt.Fprintln(os.Stderr, "Warning: "+plainLine(res.Warning))
	}
	if res.HookError != "" {
		fmt.Fprintf(os.Stderr, "Warning: %s. The worktree and the session are kept.\n", res.HookError)
	}
	if line := setupStartedLine(res.Setup, res.SetupError); line != "" {
		fmt.Println(line)
	}
	switch res.PromptStatus {
	case "":
	case "pending":
		fmt.Println("The prompt is typed once the agent is ready.")
	case "sent":
		fmt.Println("The prompt was typed and taken.")
	default:
		fmt.Printf("The prompt is %s. %s\n", plainLine(res.PromptStatus), plainLine(res.PromptNote))
	}
	if promptFailed {
		target := res.Session
		if host != "" {
			target = host + ":" + target
		}
		fmt.Printf("Look at the agent with 'tuios capture-pane -s %s'.\n", target)
		return &statusError{code: 1}
	}
	if detach {
		if host != "" {
			fmt.Printf("Attach with 'tuios attach --host %s %s'.\n", host, res.Session)
			return nil
		}
		fmt.Printf("Attach with 'tuios attach %s'.\n", res.Session)
		return nil
	}
	return showMadeSession(t.host, res.Session)
}

func listWorktrees(repo, group string, changes bool) ([]worktreeRow, error) {
	return listWorktreesOn("", repo, group, changes)
}

func listWorktreesOn(host, repo, group string, changes bool) ([]worktreeRow, error) {
	t, err := dialHost(host)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	params := map[string]any{"changes": changes}
	if repo != "" {
		params["repo"] = repo
	}
	if group != "" {
		params["group"] = group
	}
	raw, err := t.client.CallWithTimeout("list-worktrees", params, 60*time.Second)
	if err != nil {
		return nil, t.explain("list-worktrees", err)
	}
	var res struct {
		Worktrees []worktreeRow `json:"worktrees"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, errfmt.Errorf("failed to parse response: %w", err)
	}
	return res.Worktrees, nil
}

func runWorktreeList(host, repo, group string, jsonOutput bool, changes bool) error {
	rows, err := listWorktreesOn(host, repo, group, changes)
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	if jsonOutput {
		return printJSON(rows)
	}
	if len(rows) == 0 {
		if host != "" && host != "local" {
			fmt.Printf("No worktree sessions on %s. Create one with 'tuios worktree new <branch> --host %s'.\n", host, host)
			return nil
		}
		fmt.Println("No worktree sessions. Create one with 'tuios worktree new <branch>'.")
		return nil
	}
	fmt.Println(renderWorktreeTable(rows))
	fmt.Printf("\n%s\n", plural.Count(len(rows), "worktree session"))
	return nil
}

func renderWorktreeTable(rows []worktreeRow) string {
	cells := make([][]string, 0, len(rows))
	for _, r := range rows {
		status := "detached"
		if r.Attached {
			status = "attached"
		}
		if r.Gone {
			status = "gone"
		}
		changes := "-"
		if r.Changes != nil && *r.Changes >= 0 {
			changes = strconv.Itoa(*r.Changes)
			if r.Ahead != nil && *r.Ahead > 0 {
				changes += fmt.Sprintf(" +%d commits", *r.Ahead)
			}
		}
		prompt := "-"
		switch r.PromptStatus {
		case session.PromptPending:
			prompt = "pending"
		case session.PromptSent:
			prompt = "sent"
		case session.PromptNotSent:
			prompt = "not sent"
		case session.PromptStalled:
			prompt = "stalled"
		case session.PromptHeld:
			prompt = "held: look at the pane"
		}
		pr := "-"
		if badge := r.PR.Badge(); badge != "" {
			pr = plainLine(strings.TrimPrefix(badge, "PR "))
		}
		merged := "-"
		if r.Merged {
			merged = "into " + r.MergedInto
		}
		cells = append(cells, []string{r.Session, r.Repo, r.Branch, orNone(r.State), changes, merged, prompt, setupCell(r.Setup), pr, lockCell(r), status})
	}
	var b strings.Builder
	b.WriteString(renderTable([]string{"SESSION", "REPO", "BRANCH", "AGENT", "CHANGES", "MERGED", "PROMPT", "SETUP", "PR", "LOCK", "STATUS"}, cells))
	for _, r := range rows {
		if r.Locked && r.LockReason != "" {
			fmt.Fprintf(&b, "\n%s is locked: %s.", r.Session, plainLine(r.LockReason))
		}
	}
	return b.String()
}

func lockCell(r worktreeRow) string {
	switch {
	case !r.Locked:
		return "-"
	case r.LockStale:
		return "stale lock"
	}
	return "locked"
}

func setupCell(s *session.WorktreeSetup) string {
	if s == nil {
		return "-"
	}
	if s.State == session.SetupFailed && s.Exit != nil {
		return fmt.Sprintf("failed, exit %d", *s.Exit)
	}
	return s.State
}

func setupStartedLine(s *session.WorktreeSetup, setupErr string) string {
	switch {
	case setupErr != "":
		return "The setup did not start: " + plainLine(setupErr) + "."
	case s == nil:
		return ""
	case s.Async:
		return fmt.Sprintf("Setup '%s' runs in the window setup. The agent starts now.", plainLine(s.Command))
	default:
		return fmt.Sprintf("Setup '%s' runs in the window setup. The agent starts when it passes.", plainLine(s.Command))
	}
}

func renderTable(headers []string, rows [][]string) string {
	return table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("8"))).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			base := lipgloss.NewStyle().Padding(0, 1)
			if row == table.HeaderRow {
				return base.Bold(true).Foreground(lipgloss.Color("12"))
			}
			if col == 0 {
				return base.Foreground(lipgloss.Color("3")).Bold(true)
			}
			return base
		}).Render()
}

func runWorktreeRemove(target string, stash, force, keepSession, jsonOutput bool) error {
	host, name := splitHostSession(target)
	t, err := dialHost(host)
	if err != nil {
		return err
	}
	defer t.Close()
	raw, err := t.client.CallWithTimeout("remove-worktree", map[string]any{
		"session":      name,
		"stash":        stash,
		"force":        force,
		"keep_session": keepSession,
	}, 60*time.Second)
	if err != nil {
		return reportVerbError(t.explain("remove-worktree", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res removedWorktree
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	fmt.Println(res.sentences())
	return nil
}

type removedWorktree struct {
	Session         string `json:"session"`
	Branch          string `json:"branch"`
	Path            string `json:"path"`
	Changes         int    `json:"changes"`
	Ignored         int    `json:"ignored"`
	Stashed         bool   `json:"stashed"`
	StashMessage    string `json:"stash_message"`
	Discarded       bool   `json:"discarded"`
	SessionKilled   bool   `json:"session_killed"`
	ClientsSwitched int    `json:"clients_switched"`
	Gone            bool   `json:"gone"`
	Note            string `json:"note"`
}

func (r removedWorktree) sentences() string {
	var b strings.Builder
	if r.Gone {
		fmt.Fprintf(&b, "%s\n", r.Note)
	} else {
		fmt.Fprintf(&b, "Removed worktree %s. Branch %s is kept.\n", r.Path, r.Branch)
	}
	switch {
	case r.Stashed:
		fmt.Fprintf(&b, "%d uncommitted %s %s in git stash as '%s'.\n", r.Changes, plural.Word(r.Changes, "change", "changes"), plural.Word(r.Changes, "is", "are"), r.StashMessage)
	case r.Discarded:
		fmt.Fprintf(&b, "%d uncommitted %s %s discarded.\n", r.Changes, plural.Word(r.Changes, "change", "changes"), plural.Word(r.Changes, "was", "were"))
	}
	if r.Ignored > 0 {
		fmt.Fprintf(&b, "%d ignored %s deleted, and git never stashes ignored files.\n", r.Ignored, plural.Word(r.Ignored, "file was", "files were"))
	}
	if r.ClientsSwitched > 0 {
		fmt.Fprintf(&b, "Switched %d %s to another session.\n", r.ClientsSwitched, plural.Word(r.ClientsSwitched, "client", "clients"))
	}
	if r.SessionKilled {
		fmt.Fprintf(&b, "Killed session '%s'.", r.Session)
	} else {
		fmt.Fprintf(&b, "Session '%s' is still running.", r.Session)
	}
	return b.String()
}

func runWorktreeDiff(name string, stat bool) error {
	if host, session := splitHostSession(name); host != "" {
		return &diagnosticError{
			What:  fmt.Sprintf("worktree diff reads the worktree's files, and %s is on %s.", session, host),
			Cause: "the diff is made by git on this machine.",
			Fix:   fmt.Sprintf("run 'tuios worktree pull %s' to bring its work here and diff it, or 'tuios worktree diff %s' on %s.", name, session, host),
		}
	}
	rows, err := listWorktrees("", "", false)
	if err != nil {
		return err
	}
	var row *worktreeRow
	for i := range rows {
		if rows[i].Session == name {
			row = &rows[i]
		}
	}
	if row == nil {
		return &diagnosticError{
			What:  fmt.Sprintf("session %q is not a worktree session.", name),
			Cause: "it is not in the worktree listing.",
			Fix:   "run 'tuios worktree ls'.",
		}
	}
	if row.Gone {
		return &diagnosticError{
			What:  fmt.Sprintf("the worktree of %q is gone.", name),
			Cause: row.Path + " no longer exists.",
		}
	}
	if row.Base != "" {
		log, err := worktree.Log(row.Path, row.Base)
		if err != nil {
			return err
		}
		if log = strings.TrimSpace(log); log != "" {
			fmt.Printf("commits on %s since %s:\n%s\n\n", row.Branch, row.Base, log)
		}
	}
	diff, err := worktree.Diff(row.Path, stat)
	if err != nil {
		return err
	}
	if strings.TrimSpace(diff) == "" {
		fmt.Printf("%s has no uncommitted changes.\n", row.Session)
		return nil
	}
	fmt.Print(diff)
	if !strings.HasSuffix(diff, "\n") {
		fmt.Println()
	}
	return nil
}

type fanOptions struct {
	host              string
	clone             bool
	count             int
	agents            []string
	prompt            string
	prompts           []string
	env               map[string]string
	explicitEnv       bool
	repo, base, name  string
	join              string
	grants            []string
	task, taskSession string
	setup             *setupFlags
	lowMemory         bool
}

func fanCallerEnv(flags []string, getenv func(string) string, environ []string) (map[string]string, error) {
	env := map[string]string{}
	if path := getenv("PATH"); path != "" {
		env["PATH"] = path
	}
	have := map[string]bool{}
	for _, kv := range environ {
		if k, _, ok := strings.Cut(kv, "="); ok {
			have[k] = true
		}
	}
	for _, f := range flags {
		if k, v, ok := strings.Cut(f, "="); ok {
			env[k] = v
			continue
		}
		if !have[f] {
			return nil, errfmt.Errorf("--env %s: this shell has no variable %s. Pass --env %s=VALUE to set one", f, f, f)
		}
		env[f] = getenv(f)
	}
	return env, nil
}

func runFan(o fanOptions, wait, jsonOutput bool) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	if o.host == hostAny {
		if len(o.agents) > 1 || o.task != "" || o.repo != "" {
			return errors.New("--host any places one --agent, in this repository, with no --task or --repo. Name the host instead")
		}
		agent := o.agents[0]
		url, err := originHere()
		if err != nil {
			return err
		}
		ans, err := placeAgent(placeRequest{agent: agent, repoURL: url, clone: o.clone})
		if err != nil {
			return reportVerbError(err, jsonOutput)
		}
		if !jsonOutput {
			fmt.Println(placedLine(ans))
		}
		o.host = ans.Host
		o.clone = o.clone || ans.Clone
		if o.host == "" {
			o.clone = false
		}
	}
	if o.host != "" && o.host != "local" {
		if o.explicitEnv {
			return errors.New("--env passes this shell's variables to agents on this machine, and a call to another machine may not carry any. Set them in the host's environment instead")
		}
		o.env = nil
	}
	params, err := repoParams(o.host, o.repo, o.clone)
	if err != nil {
		return err
	}
	if o.count > 0 {
		params["count"] = o.count
	}
	if len(o.agents) == 1 {
		params["agent"] = o.agents[0]
	} else {
		params["agents"] = o.agents
	}
	if len(o.prompts) > 0 {
		params["prompts"] = o.prompts
	} else {
		params["prompt"] = o.prompt
	}
	if len(o.env) > 0 {
		params["env"] = o.env
	}
	if o.base != "" {
		params["base"] = o.base
	}
	if o.name != "" {
		params["name"] = o.name
	}
	if o.join != "" {
		params["join"] = o.join
	}
	if o.lowMemory {
		params["low_memory"] = true
	}
	if len(o.grants) > 0 {
		params["grants"] = o.grants
	}
	if o.task != "" {
		params["task"] = o.task
	}
	if o.taskSession != "" {
		params["task_session"] = o.taskSession
	}
	if o.setup != nil {
		o.setup.params(params)
	}
	t, err := dialHost(o.host)
	if err != nil {
		return err
	}
	raw, err := t.client.CallWithTimeout("fan", params, 5*time.Minute)
	var callErr *session.VerbCallError
	if err != nil && !o.explicitEnv && errors.As(err, &callErr) && callErr.Code == session.ErrVerbInvalidParams &&
		callErr.Hint != nil && callErr.Hint.Param == "env" && params["env"] != nil {
		delete(params, "env")
		raw, err = t.client.CallWithTimeout("fan", params, 5*time.Minute)
	}
	t.Close()
	if err != nil {
		return reportVerbError(explainHostedVerb(t, "fan", err), jsonOutput)
	}
	raw = t.result(raw)
	var res struct {
		Group    string `json:"group"`
		Agent    string `json:"agent"`
		Command  string `json:"command"`
		Sessions []struct {
			Session   string                 `json:"session"`
			Branch    string                 `json:"branch"`
			Path      string                 `json:"path"`
			Command   string                 `json:"command"`
			HookError string                 `json:"hook_error"`
			Setup     *session.WorktreeSetup `json:"setup"`
		} `json:"sessions"`
		Warning string `json:"warning"`
		Task    *struct {
			ID string `json:"id"`
		} `json:"task"`
		TaskNote string `json:"task_note"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if !jsonOutput {
		fmt.Printf("Started %d %s on %s%s. Each prompt is sent when its agent is ready.\n", len(res.Sessions), plural.Word(len(res.Sessions), "agent", "agents"), res.Group, t.on())
		for _, s := range res.Sessions {
			line := fmt.Sprintf("  %s  %s  %s", s.Session, s.Branch, s.Path)
			if len(o.agents) > 1 && s.Command != "" {
				line += "  " + s.Command
			}
			fmt.Println(line)
		}
		if res.Warning != "" {
			fmt.Fprintln(os.Stderr, "Warning: "+plainLine(res.Warning))
		}
		if len(res.Sessions) > 0 {
			if line := setupStartedLine(res.Sessions[0].Setup, ""); line != "" {
				fmt.Println(strings.Replace(line, "The agent starts", "Each agent starts", 1))
			}
		}
		for _, s := range res.Sessions {
			if s.HookError != "" {
				fmt.Fprintf(os.Stderr, "Warning: %s: %s. The worktree and the session are kept.\n", s.Session, s.HookError)
			}
		}
		switch {
		case res.Task != nil:
			fmt.Printf("Task %s follows the fan.\n", plainLine(res.Task.ID))
		case res.TaskNote != "":
			fmt.Println(plainLine(res.TaskNote))
		}
		if t.host != "" {
			fmt.Printf("Watch them with 'tuios worktree ls --host %s --group %s'. Keep one with 'tuios fan keep %s:<session>', or bring its work here with 'tuios worktree pull %s:<session>'.\n", t.host, res.Group, t.host, t.host)
		} else {
			fmt.Printf("Watch them with 'tuios worktree ls --group %s'. Keep one with 'tuios fan keep <session>'.\n", res.Group)
		}
	}
	if !wait {
		if jsonOutput {
			return printVerbResult(raw, true)
		}
		return nil
	}
	rows, err := waitFanPrompts(t.host, res.Group)
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	if jsonOutput {
		return printJSON(rows)
	}
	for _, r := range rows {
		switch r.PromptStatus {
		case session.PromptSent:
			fmt.Printf("%s: prompt sent.\n", r.Session)
		case session.PromptStalled:
			fmt.Printf("%s: prompt typed, not taken. %s\n", r.Session, r.PromptNote)
		default:
			fmt.Printf("%s: prompt not sent. %s\n", r.Session, r.PromptNote)
		}
	}
	return nil
}

func waitFanPrompts(host, group string) ([]worktreeRow, error) {
	for {
		rows, err := listWorktreesOn(host, "", group, false)
		if err != nil {
			return nil, err
		}
		pending := false
		for _, r := range rows {
			if session.PromptWaiting(r.PromptStatus) {
				pending = true
			}
		}
		if !pending {
			return rows, nil
		}
		time.Sleep(time.Second)
	}
}

type fanKeepOutcome struct {
	Session string `json:"session"`
	Removed bool   `json:"removed"`
	Note    string `json:"note"`
}

type fanKeepMerge struct {
	on         bool
	mode, into string
}

func runFanKeep(target string, stash, force, jsonOutput bool, merge fanKeepMerge) error {
	host, winner := splitHostSession(target)
	t, err := dialHost(host)
	if err != nil {
		return err
	}
	params := map[string]any{"session": winner, "stash": stash, "force": force}
	if merge.on {
		params["merge"] = true
		if merge.mode != "" {
			params["merge_mode"] = merge.mode
		}
		if merge.into != "" {
			params["into"] = merge.into
		}
	}
	raw, err := t.client.CallWithTimeout("keep-fan", params, 5*time.Minute)
	t.Close()
	if err != nil {
		if merge.on {
			return shipFailed(t, "keep-fan", err, jsonOutput)
		}
		return reportVerbError(t.explain("keep-fan", err), jsonOutput)
	}
	var res struct {
		Kept    string            `json:"kept"`
		Branch  string            `json:"branch"`
		Group   string            `json:"group"`
		Left    int               `json:"left"`
		Removed []json.RawMessage `json:"removed"`
		Merge   *shipMergeResult  `json:"merge"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	outcomes := make([]fanKeepOutcome, 0, len(res.Removed))
	for _, entry := range res.Removed {
		var head struct {
			Session string `json:"session"`
			Removed bool   `json:"removed"`
			Note    string `json:"note"`
			Code    string `json:"code"`
		}
		if err := jsonx.Unmarshal(entry, &head); err != nil {
			return errfmt.Errorf("failed to parse response: %w", err)
		}
		if !head.Removed {
			note := head.Note
			if head.Code == session.ErrVerbWorktreeDirty {
				note += " Pass --stash to keep the changes in git stash, or --force to discard them."
			}
			outcomes = append(outcomes, fanKeepOutcome{Session: head.Session, Note: note})
			continue
		}
		var removed removedWorktree
		if err := jsonx.Unmarshal(entry, &removed); err != nil {
			return errfmt.Errorf("failed to parse response: %w", err)
		}
		outcomes = append(outcomes, fanKeepOutcome{Session: head.Session, Removed: true, Note: removed.sentences()})
	}
	return reportFanKeep(t, res.Kept, res.Branch, res.Group, outcomes, res.Left, res.Merge, jsonOutput)
}

func reportFanKeep(t *verbTarget, winner, branch, group string, outcomes []fanKeepOutcome, left int, merge *shipMergeResult, jsonOutput bool) error {
	if jsonOutput {
		out := map[string]any{"kept": winner, "group": group, "siblings": outcomes, "left": left}
		if t.host != "" {
			out["host"] = t.host
		}
		if merge != nil {
			out["merge"] = merge
		}
		return printJSON(out)
	}
	fmt.Printf("Kept %s on %s%s.\n", winner, branch, t.on())
	if merge != nil {
		fmt.Print(merge.sentences())
	}
	for _, o := range outcomes {
		fmt.Println(strings.TrimRight(o.Note, "\n"))
	}
	if left > 0 {
		return &statusError{code: 1}
	}
	return nil
}

func completeWorktreeSessions(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	rows, err := listWorktrees("", "", false)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		if !r.Main {
			names = append(names, r.Session)
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
