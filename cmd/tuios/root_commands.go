package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/spf13/cobra"
	"tuios.dev/shot"
)

func newLsCommand() *cobra.Command {
	var lsJSON bool
	var lsAllHosts bool
	var lsHost string
	var lsWait time.Duration
	lsCmd := &cobra.Command{
		Use:     "ls",
		Short:   "List the tuios sessions",
		Aliases: []string{"list-sessions"},
		RunE: func(_ *cobra.Command, _ []string) error {
			if lsAllHosts || lsHost != "" {
				return runListSessionsAllHosts(lsHost, lsWait, lsJSON)
			}
			return runListSessions(lsJSON)
		},
	}
	addJSONFlag(lsCmd, &lsJSON)
	lsCmd.Flags().BoolVar(&lsAllHosts, "all-hosts", false, "List sessions on this machine and on every host in the [hosts] config table")
	addHostsWaitFlag(lsCmd, &lsWait)
	lsCmd.Flags().StringVar(&lsHost, "host", "", "List sessions on one host by name (\"local\" means this machine)")
	return lsCmd
}

func newListClientsCommand() *cobra.Command {
	var listClientsJSON bool
	listClientsCmd := &cobra.Command{
		Use:   "list-clients",
		Short: "List the clients connected to the daemon",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runListClients(listClientsJSON)
		},
	}
	addJSONFlag(listClientsCmd, &listClientsJSON)
	return listClientsCmd
}

func newKillSessionCommand() *cobra.Command {
	killSessionCmd := &cobra.Command{
		Use:   "kill-session <session-name>",
		Short: "Kill a tuios session",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runKillSession(args[0])
		},
	}
	return killSessionCmd
}

func newResurrectCommand() *cobra.Command {
	var resurrectJSON bool
	resurrectCmd := &cobra.Command{
		Use:     "resurrect [session-name]",
		Short:   "Restore a saved session",
		Aliases: []string{"restore"},
		Args:    cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runResurrect(name, resurrectJSON)
		},
	}
	addJSONFlag(resurrectCmd, &resurrectJSON, "List the saved sessions as JSON")
	return resurrectCmd
}

func newStartDaemonCommand() *cobra.Command {
	startDaemonCmd := &cobra.Command{
		Use:    "start-server",
		Short:  "Start the tuios daemon",
		Hidden: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runDaemon(false, false)
		},
	}
	return startDaemonCmd
}

func newKillDaemonCommand() *cobra.Command {
	var killRestart bool
	killDaemonCmd := &cobra.Command{
		Use:   "kill-server",
		Short: "Stop the tuios daemon",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runKillDaemon(killRestart)
		},
	}
	killDaemonCmd.Flags().BoolVar(&killRestart, "restart", false, "Tell the attached clients that a new daemon follows, so they attach to it again")
	return killDaemonCmd
}

func newCapturePaneCommand() *cobra.Command {
	var capturePaneSession string
	var capturePaneWindow string
	var capturePaneScrollback bool
	var capturePaneANSI bool
	var capturePaneResolved bool
	var capturePanePalette []string
	var capturePaneLines int
	var capturePaneLastCommand bool
	var capturePaneUnwrap, capturePaneTrim bool
	var capturePaneCommands int
	var capturePaneJSON bool
	capturePaneCmd := &cobra.Command{
		Use:   "capture-pane [window]",
		Short: "Capture the content of a pane",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				if capturePaneWindow != "" && capturePaneWindow != args[0] {
					return errfmt.Errorf("capture-pane got two windows, -w %s and %s. Name one", capturePaneWindow, args[0])
				}
				capturePaneWindow = args[0]
			}
			linesSet := cmd.Flags().Changed("lines")
			explicit := cmd.Flags().Changed("commands")
			if explicit {
				if capturePaneCommands < 1 {
					return errors.New("--commands takes a number of 1 or more")
				}
				if linesSet || capturePaneLastCommand || capturePaneUnwrap {
					return errors.New("--commands takes no --lines, --last-command or --unwrap. Use one of them")
				}
				capturePaneScrollback = true
			}
			capped := capturePaneScrollback && !capturePaneLastCommand && !linesSet && !explicit
			commands := 0
			switch {
			case explicit:
				commands = capturePaneCommands
				capturePaneLines = captureScrollbackCap
			case capped:
				capturePaneLines = captureScrollbackCap
				if !capturePaneUnwrap {
					commands = captureDefaultCommands
				}
			}
			return runCapturePane(captureOptions{
				capped: capped, commands: commands, explicitCommands: explicit,
				session: capturePaneSession, window: capturePaneWindow,
				scrollback: capturePaneScrollback, ansi: capturePaneANSI, resolved: capturePaneResolved,
				palette: capturePanePalette, lines: capturePaneLines, lastCommand: capturePaneLastCommand,
				unwrap: capturePaneUnwrap, trim: capturePaneTrim, jsonOut: capturePaneJSON,
			})
		},
	}
	capturePaneCmd.Flags().BoolVar(&capturePaneLastCommand, "last-command", false, "Capture only what the last finished command printed (needs OSC 133 shell integration)")
	addSessionFlag(capturePaneCmd, &capturePaneSession, "Target session")
	addWindowFlag(capturePaneCmd, &capturePaneWindow, "Target window by name or ID")
	capturePaneCmd.Flags().BoolVarP(&capturePaneScrollback, "scrollback", "S", false, "Include the scrollback history. Without --lines, keep the last 3 commands in at most 2000 lines")
	capturePaneCmd.Flags().IntVar(&capturePaneCommands, "commands", 0, "Keep the last N commands of the scrollback in at most 2000 lines. Needs OSC 133 marks")
	capturePaneCmd.Flags().BoolVar(&capturePaneANSI, "ansi", false, "Preserve ANSI escape codes")
	capturePaneCmd.Flags().BoolVar(&capturePaneResolved, "resolved", false, "Rewrite ANSI index colours to 24-bit RGB")
	capturePaneCmd.Flags().StringSliceVar(&capturePanePalette, "palette", nil, "16 hex colours (#rrggbb) to resolve against (default: xterm)")
	capturePaneCmd.Flags().IntVar(&capturePaneLines, "lines", 0, "Keep only the last N lines. 0 keeps all")
	capturePaneCmd.Flags().BoolVar(&capturePaneUnwrap, "unwrap", false, "Join the rows that the pane wrapped, so each line is one line")
	capturePaneCmd.Flags().BoolVar(&capturePaneTrim, "trim", false, "Drop the blank lines at the end")
	addJSONFlag(capturePaneCmd, &capturePaneJSON)
	return capturePaneCmd
}

func newScreenshotCommand() *cobra.Command {
	var shotReq screenshotRequest
	screenshotCmd := &cobra.Command{
		Use:   "screenshot",
		Short: "Save a pane as an image file",
		RunE: func(cmd *cobra.Command, _ []string) error {
			shotReq.copy = !cmd.Flags().Changed("no-copy")
			if cmd.Flags().Changed("copy") {
				shotReq.copy = shotReq.copy && cmd.Flags().Lookup("copy").Value.String() == "true"
			}
			return runScreenshot(shotReq)
		},
	}
	addSessionFlag(screenshotCmd, &shotReq.session, "Target session")
	addWindowFlag(screenshotCmd, &shotReq.window, "Target window by name or ID")
	screenshotCmd.Flags().StringVarP(&shotReq.format, "format", "f", "", "Output format: png, svg, ansi, html or txt")
	screenshotCmd.Flags().StringVar(&shotReq.theme, "theme", "", "Render in this theme instead of the session's")
	screenshotCmd.Flags().StringVar(&shotReq.frame, "frame", "", "Dressing around the capture: window, plain or none")
	screenshotCmd.Flags().StringVarP(&shotReq.out, "out", "o", "", "Write here instead of a generated name")
	screenshotCmd.Flags().BoolVarP(&shotReq.scrollback, "scrollback", "S", false, "Put the pane's history above the screen")
	screenshotCmd.Flags().IntVar(&shotReq.lines, "lines", 0, "Bound the history to the last N rows")
	screenshotCmd.Flags().BoolVar(&shotReq.cursor, "cursor", false, "Draw the cursor cell")
	screenshotCmd.Flags().BoolVar(&shotReq.noCopy, "no-copy", false, "Do not try to copy the image to the clipboard")
	screenshotCmd.Flags().BoolVar(&shotReq.copy, "copy", true, "Try to copy the image to the clipboard")
	addJSONFlag(screenshotCmd, &shotReq.jsonOutput)
	_ = screenshotCmd.RegisterFlagCompletionFunc("format", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return shot.Formats, cobra.ShellCompDirectiveNoFileComp
	})
	_ = screenshotCmd.RegisterFlagCompletionFunc("theme", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return theme.AvailableThemes(), cobra.ShellCompDirectiveNoFileComp
	})
	return screenshotCmd
}

func newSetAgentStateCommand() *cobra.Command {
	var setAgentStateSession string
	var setAgentStateWindow string
	var setAgentStateMessage string
	var setAgentStateSource string
	var setAgentStateHarness string
	var setAgentStateExtra setAgentStateExtras
	setAgentStateCmd := &cobra.Command{
		Use:       "set-agent-state <state>",
		Short:     "Report a pane's agent state to the running session",
		Args:      cobra.ExactArgs(1),
		ValidArgs: session.AgentStateNames,
		RunE: func(_ *cobra.Command, args []string) error {
			return runSetAgentState(setAgentStateSession, setAgentStateWindow, args[0],
				setAgentStateMessage, setAgentStateSource, setAgentStateHarness, setAgentStateExtra)
		},
	}
	setAgentStateCmd.Flags().StringVar(&setAgentStateExtra.kind, "kind", "", "What a needs_input state waits for: approval, question or auth. With errored, usage_limit reports limit_reached")
	setAgentStateCmd.Flags().StringVar(&setAgentStateExtra.sessionID, "agent-session-id", "", "The harness's own conversation id, stored on the pane for a later resume")
	setAgentStateCmd.Flags().StringVar(&setAgentStateExtra.transcriptPath, "transcript-path", "", "The transcript file the harness writes, joined exactly instead of searched for")
	setAgentStateCmd.Flags().StringVar(&setAgentStateExtra.ifState, "if-state", "", "Apply only when the pane is in one of these comma-separated states")
	addSessionFlag(setAgentStateCmd, &setAgentStateSession)
	addWindowFlag(setAgentStateCmd, &setAgentStateWindow)
	setAgentStateCmd.Flags().StringVarP(&setAgentStateMessage, "message", "m", "", "Optional short note reported with the state")
	setAgentStateCmd.Flags().StringVar(&setAgentStateSource, "source", "", "Where the state came from: report, osc, screen, stall (default: report)")
	setAgentStateCmd.Flags().StringVar(&setAgentStateHarness, "harness", "", "Id of the harness the state is about, e.g. claude-code")
	_ = setAgentStateCmd.RegisterFlagCompletionFunc("source", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return session.AgentSourceNames, cobra.ShellCompDirectiveNoFileComp
	})
	return setAgentStateCmd
}

func newSetAgentMetaCommand() *cobra.Command {
	var setAgentMetaSession string
	var setAgentMetaWindow string
	var setAgentMetaSource string
	var setAgentMetaTTL time.Duration
	var setAgentMetaClear bool
	var setAgentMetaJSON bool
	setAgentMetaCmd := &cobra.Command{
		Use:   "set-agent-meta [key=value ...]",
		Short: "Record display metadata about a pane's agent",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 && !setAgentMetaClear {
				return errfmt.Errorf("give at least one key=value, or --clear")
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			return runSetAgentMeta(setAgentMetaSession, setAgentMetaWindow, args,
				setAgentMetaSource, setAgentMetaTTL, setAgentMetaClear, setAgentMetaJSON)
		},
	}
	addSessionFlag(setAgentMetaCmd, &setAgentMetaSession)
	addWindowFlag(setAgentMetaCmd, &setAgentMetaWindow)
	setAgentMetaCmd.Flags().StringVar(&setAgentMetaSource, "source", "", "Who is writing, so --clear removes only this writer's keys")
	setAgentMetaCmd.Flags().DurationVar(&setAgentMetaTTL, "ttl", 0, "Drop the keys set by this call after this long (default: keep until removed)")
	setAgentMetaCmd.Flags().BoolVar(&setAgentMetaClear, "clear", false, "Remove every key this source wrote (every key with no --source) first")
	addJSONFlag(setAgentMetaCmd, &setAgentMetaJSON)
	return setAgentMetaCmd
}

func newSetAgentSessionCommand() *cobra.Command {
	var setAgentSessionSession string
	var setAgentSessionWindow string
	var setAgentSessionHarness string
	setAgentSessionCmd := &cobra.Command{
		Use:   "set-agent-session <agent-session-id>",
		Short: "Record which conversation a pane's agent runs, without changing its state",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runSetAgentSession(setAgentSessionSession, setAgentSessionWindow, setAgentSessionHarness, args[0])
		},
	}
	addSessionFlag(setAgentSessionCmd, &setAgentSessionSession)
	addWindowFlag(setAgentSessionCmd, &setAgentSessionWindow)
	setAgentSessionCmd.Flags().StringVar(&setAgentSessionHarness, "harness", "", "Id of the harness the conversation belongs to, e.g. qwen (required)")
	_ = setAgentSessionCmd.MarkFlagRequired("harness")
	return setAgentSessionCmd
}

func newGetAgentStateCommand() *cobra.Command {
	var getAgentStateSession string
	var getAgentStateWindow string
	var getAgentStateJSON bool
	getAgentStateCmd := &cobra.Command{
		Use:   "get-agent-state",
		Short: "Read a pane's reported agent state",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runGetAgentState(getAgentStateSession, getAgentStateWindow, getAgentStateJSON)
		},
	}
	addSessionFlag(getAgentStateCmd, &getAgentStateSession)
	addWindowFlag(getAgentStateCmd, &getAgentStateWindow)
	addJSONFlag(getAgentStateCmd, &getAgentStateJSON)
	return getAgentStateCmd
}

func newExplainAgentDetectCommand() *cobra.Command {
	var explainDetectSession string
	var explainDetectWindow string
	var explainDetectJSON bool
	explainAgentDetectCmd := &cobra.Command{
		Use:   "explain-agent-detect",
		Short: "Show what the agent detector sees in a pane",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runExplainAgentDetect(explainDetectSession, explainDetectWindow, explainDetectJSON)
		},
	}
	addSessionFlag(explainAgentDetectCmd, &explainDetectSession)
	addWindowFlag(explainAgentDetectCmd, &explainDetectWindow)
	addJSONFlag(explainAgentDetectCmd, &explainDetectJSON)
	return explainAgentDetectCmd
}

func newExplainAgentScreenCommand() *cobra.Command {
	var explainScreenSession string
	var explainScreenWindow string
	var explainScreenHarness string
	var explainScreenLines int
	var explainScreenJSON bool
	explainAgentScreenCmd := &cobra.Command{
		Use:   "explain-agent-screen",
		Short: "Show what a harness's screen rules make of a pane",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runExplainAgentScreen(explainScreenSession, explainScreenWindow,
				explainScreenHarness, explainScreenLines, explainScreenJSON)
		},
	}
	addSessionFlag(explainAgentScreenCmd, &explainScreenSession)
	addWindowFlag(explainAgentScreenCmd, &explainScreenWindow)
	explainAgentScreenCmd.Flags().StringVar(&explainScreenHarness, "harness", "", "Run this harness's rules instead of the one the pane is attributed to")
	explainAgentScreenCmd.Flags().IntVar(&explainScreenLines, "lines", 0, "Read this many lines from the bottom instead of the manifest's")
	addJSONFlag(explainAgentScreenCmd, &explainScreenJSON)
	return explainAgentScreenCmd
}

func newSendTextCommand() *cobra.Command {
	var sendTextSession string
	var sendTextWindow string
	var sendTextJSON bool
	var sendTextEnter, sendTextSubmit, sendTextAllowBlocked bool
	sendTextCmd := &cobra.Command{
		Use:   "send-text <text>",
		Short: "Write text verbatim to a pane",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runSendText(sendTextSession, sendTextWindow, args[0], sendTextEnter, sendTextSubmit, sendTextAllowBlocked, sendTextJSON)
		},
	}
	addSessionFlag(sendTextCmd, &sendTextSession)
	addWindowFlag(sendTextCmd, &sendTextWindow)
	addJSONFlag(sendTextCmd, &sendTextJSON)
	sendTextCmd.Flags().BoolVar(&sendTextEnter, "enter", false, "Paste the text, then press Enter. For an agent, print an ID for read-agent --answer-to")
	sendTextCmd.Flags().BoolVar(&sendTextSubmit, "submit", false, "Send a prompt to an idle agent and wait until the agent takes it")
	sendTextCmd.Flags().BoolVar(&sendTextAllowBlocked, "allow-blocked", false, "From a pane, type into a pane that waits on a prompt. Read the prompt first")
	sendTextCmd.MarkFlagsMutuallyExclusive("submit", "enter")
	sendTextCmd.MarkFlagsMutuallyExclusive("submit", "allow-blocked")
	return sendTextCmd
}

func newNewWindowCommand() *cobra.Command {
	var newWindowSession string
	var newWindowWorkspace string
	var newWindowCwd string
	var newWindowNoFocus bool
	var newWindowHost string
	var newWindowGrants []string
	var newWindowJSON bool
	var newWindowPrintID bool
	var newWindowKind, newWindowURI string
	var newWindowKeepOpen, newWindowWait bool
	var newWindowTimeout int
	var newWindowShellIntegration string
	var newWindowRex, newWindowRexBlock string
	newWindowCmd := &cobra.Command{
		Use:   "new-window [name] [command...]",
		Short: "Open a new pane in a session",
		Args:  cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			var command []string
			if len(args) > 0 {
				name = args[0]
				command = args[1:]
			}
			workspace, newWorkspace, err := parseWorkspaceArg(newWindowWorkspace)
			if err != nil {
				return err
			}
			if newWindowRexBlock != "" && newWindowRex == "" {
				newWindowRex = "local"
			}
			if newWindowRex != "" {
				if len(command) > 0 || newWindowHost != "" {
					return errors.New("--rex runs a Rex shell, so it takes no command and no --host")
				}
				self, err := os.Executable()
				if err != nil {
					self = "tuios"
				}
				command = []string{self, "rex-attach", newWindowRex}
				if newWindowRexBlock != "" {
					command = append(command, "--block", newWindowRexBlock)
				}
			}
			return runNewWindow(newWindowOptions{
				session: newWindowSession, name: name, workspace: workspace, newWorkspace: newWorkspace, cwd: newWindowCwd,
				focus: !newWindowNoFocus, command: command, host: newWindowHost, grants: newWindowGrants,
				kind: newWindowKind, uri: newWindowURI, jsonOut: newWindowJSON, printID: newWindowPrintID,
				keepOpen: newWindowKeepOpen, wait: newWindowWait, timeout: newWindowTimeout,
				shellIntegration: newWindowShellIntegration, closeOnExit: newWindowRex != "",
			})
		},
	}
	addSessionFlag(newWindowCmd, &newWindowSession)
	newWindowCmd.Flags().StringVar(&newWindowWorkspace, "workspace", "", "Workspace to open the window on: a number, or new for the first empty one (default: the calling pane's workspace, else the one the session shows)")
	newWindowCmd.Flags().StringVar(&newWindowCwd, "cwd", "", "Directory to start the shell in (default: the calling pane's, else the focused pane's)")
	newWindowCmd.Flags().BoolVar(&newWindowNoFocus, "no-focus", false, "Leave the focus where it is")
	newWindowCmd.Flags().StringVar(&newWindowHost, "host", "", "Run the window's process on this machine from the [hosts] table (default: this machine)")
	newWindowCmd.Flags().StringSliceVar(&newWindowGrants, "grants", nil, "Separate grants with commas. Use read, write, mail, fan, files, task, respond, admin or none")
	addJSONFlag(newWindowCmd, &newWindowJSON)
	newWindowCmd.Flags().BoolVar(&newWindowPrintID, "print-id", false, "Print only the new window's full id, for id=$(...)")
	newWindowCmd.Flags().StringVar(&newWindowKind, "kind", "", "What draws the window: terminal, or view, web or app for a native renderer (default: terminal)")
	newWindowCmd.Flags().StringVar(&newWindowURI, "uri", "", "What a view, web or app window shows, such as tuios://review/<pane>")
	newWindowCmd.Flags().BoolVar(&newWindowKeepOpen, "keep-open", false, "Keep the window after its program exits, with a line that shows the exit status")
	newWindowCmd.Flags().BoolVar(&newWindowWait, "wait", false, "Wait for the program to exit, and exit with its status")
	newWindowCmd.Flags().StringVar(&newWindowRex, "rex", "", "Run a shell of this Rex server as the window's program: local, a tailnet host, host:port or unix:///path")
	newWindowCmd.Flags().StringVar(&newWindowRexBlock, "rex-block", "", "With --rex: open this running Rex shell, with its screen and scrollback")
	newWindowCmd.Flags().IntVar(&newWindowTimeout, "timeout", 0, "Set the wait in milliseconds. If you omit --timeout or set it to zero, the client waits up to 24 hours")
	newWindowCmd.Flags().StringVar(&newWindowShellIntegration, "shell-integration", "", "Prompt marks in this pane's shell: auto or off (default: [shell] integration)")
	newWindowCmd.MarkFlagsMutuallyExclusive("json", "print-id")
	newWindowCmd.MarkFlagsMutuallyExclusive("wait", "print-id")
	_ = newWindowCmd.RegisterFlagCompletionFunc("workspace", cobra.FixedCompletions([]string{"new"}, cobra.ShellCompDirectiveNoFileComp))
	_ = newWindowCmd.RegisterFlagCompletionFunc("host", completeHostNames)
	_ = newWindowCmd.RegisterFlagCompletionFunc("grants", completeGrantNames)
	_ = newWindowCmd.RegisterFlagCompletionFunc("shell-integration", cobra.FixedCompletions(config.ShellIntegrationModes, cobra.ShellCompDirectiveNoFileComp))
	return newWindowCmd
}

func newFocusWindowCommand() *cobra.Command {
	var focusWindowSession string
	var focusWindowRelative string
	var focusWindowDirection string
	var focusWindowJSON bool
	focusWindowCmd := &cobra.Command{
		Use:   "focus-window [window]",
		Short: "Move the focus to a pane",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			window := ""
			if len(args) > 0 {
				window = args[0]
			}
			return runFocusWindow(focusWindowSession, window, focusWindowRelative,
				focusWindowDirection, focusWindowJSON)
		},
	}
	addSessionFlag(focusWindowCmd, &focusWindowSession)
	focusWindowCmd.Flags().StringVar(&focusWindowRelative, "relative", "", "Focus the next or prev window on this workspace")
	focusWindowCmd.Flags().StringVar(&focusWindowDirection, "direction", "", "Focus the neighbouring pane: left, right, up or down")
	addJSONFlag(focusWindowCmd, &focusWindowJSON)
	_ = focusWindowCmd.RegisterFlagCompletionFunc("relative",
		fixedCompletions("next", "prev"))
	_ = focusWindowCmd.RegisterFlagCompletionFunc("direction",
		fixedCompletions("left", "right", "up", "down"))
	return focusWindowCmd
}

func newMoveWindowCommand() *cobra.Command {
	var moveWindowSession string
	var moveWindowWindow string
	var moveWindowToSession string
	var moveWindowFollow bool
	var moveWindowJSON bool
	var moveWindowBeside, moveWindowSide string
	var moveWindowRatio int
	moveWindowCmd := &cobra.Command{
		Use:   "move-window [workspace]",
		Short: "Move a pane to another workspace or session",
		Args:  cobra.RangeArgs(0, 1),
		RunE: func(_ *cobra.Command, args []string) error {
			workspace := 0
			if len(args) == 1 {
				n, err := strconv.Atoi(args[0])
				if err != nil || n < 1 {
					return errfmt.Errorf("workspace must be a number from 1, got %q", args[0])
				}
				workspace = n
			}
			if moveWindowBeside != "" {
				if workspace != 0 || moveWindowToSession != "" || moveWindowFollow {
					return errors.New("--beside moves the window next to a pane of its session. Leave out the workspace, --to-session and --follow")
				}
				return runLayoutVerb("move-window", moveWindowSession, moveWindowWindow, map[string]any{
					"beside": moveWindowBeside, "side": moveWindowSide, "ratio": moveWindowRatio,
				}, moveWindowJSON, func(map[string]any) string { return "moved beside " + moveWindowBeside })
			}
			if workspace == 0 && moveWindowToSession == "" {
				return errors.New("give the workspace to move the window to, a session with --to-session, or a pane with --beside")
			}
			return runMoveWindow(moveWindowSession, moveWindowWindow, moveWindowToSession, workspace,
				moveWindowFollow, moveWindowJSON)
		},
	}
	addSessionFlag(moveWindowCmd, &moveWindowSession)
	addWindowFlag(moveWindowCmd, &moveWindowWindow, "Window to move by name or ID (default: focused)")
	moveWindowCmd.Flags().StringVar(&moveWindowToSession, "to-session", "", "Session to move the window to")
	moveWindowCmd.Flags().BoolVar(&moveWindowFollow, "follow", false, "Switch to that workspace after moving")
	moveWindowCmd.Flags().StringVar(&moveWindowBeside, "beside", "", "Pane to move the window next to")
	moveWindowCmd.Flags().StringVar(&moveWindowSide, "side", "", "With --beside: left, right, up or down (default: right)")
	moveWindowCmd.Flags().IntVar(&moveWindowRatio, "ratio", 0, "With --beside: the window's share of the space, in percent (default: half)")
	addJSONFlag(moveWindowCmd, &moveWindowJSON)
	_ = moveWindowCmd.RegisterFlagCompletionFunc("to-session", completeSessionNames)
	return moveWindowCmd
}

func newSetWindowCommand() *cobra.Command {
	var setWindowSession string
	var setWindowWindow string
	var setWindowName string
	var setWindowMinimize bool
	var setWindowRestore bool
	var setWindowJSON bool
	setWindowCmd := &cobra.Command{
		Use:   "set-window",
		Short: "Rename a pane or minimize it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if setWindowMinimize && setWindowRestore {
				return errfmt.Errorf("--minimize and --restore ask for opposite things. Pass one")
			}
			var name *string
			if cmd.Flags().Changed("name") {
				name = &setWindowName
			}
			var minimized *bool
			if setWindowMinimize || setWindowRestore {
				minimized = &setWindowMinimize
			}
			return runSetWindow(setWindowSession, setWindowWindow, name, minimized, setWindowJSON)
		},
	}
	addSessionFlag(setWindowCmd, &setWindowSession)
	addWindowFlag(setWindowCmd, &setWindowWindow, "Window to change by name or ID (default: focused)")
	setWindowCmd.Flags().StringVar(&setWindowName, "name", "", "New name, or \"\" to clear it")
	setWindowCmd.Flags().BoolVar(&setWindowMinimize, "minimize", false, "Minimize the window")
	setWindowCmd.Flags().BoolVar(&setWindowRestore, "restore", false, "Restore the window")
	addJSONFlag(setWindowCmd, &setWindowJSON)
	return setWindowCmd
}

func newSelectWorkspaceCommand() *cobra.Command {
	var selectWorkspaceSession string
	var selectWorkspaceJSON bool
	selectWorkspaceCmd := &cobra.Command{
		Use:   "select-workspace <workspace>",
		Short: "Show a workspace",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			workspace, err := strconv.Atoi(args[0])
			if err != nil {
				return errfmt.Errorf("workspace must be a number, got %q", args[0])
			}
			return runSelectWorkspace(selectWorkspaceSession, workspace, selectWorkspaceJSON)
		},
	}
	addSessionFlag(selectWorkspaceCmd, &selectWorkspaceSession)
	addJSONFlag(selectWorkspaceCmd, &selectWorkspaceJSON)
	return selectWorkspaceCmd
}

func newListWorkspacesCommand() *cobra.Command {
	var listWorkspacesSession string
	var listWorkspacesJSON bool
	listWorkspacesCmd := &cobra.Command{
		Use:   "list-workspaces",
		Short: "List the workspaces in a session",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runListWorkspaces(listWorkspacesSession, listWorkspacesJSON)
		},
	}
	addSessionFlag(listWorkspacesCmd, &listWorkspacesSession)
	addJSONFlag(listWorkspacesCmd, &listWorkspacesJSON)
	return listWorkspacesCmd
}

func newSetLayoutCommand() *cobra.Command {
	var setLayoutSession string
	var setLayoutTiling string
	var setLayoutEqualize bool
	var setLayoutRotate bool
	var setLayoutMasterPosition string
	var setLayoutMasters int
	var setLayoutJSON bool
	setLayoutCmd := &cobra.Command{
		Use:   "set-layout",
		Short: "Turn tiling on or off, tidy the splits, and shape the master-stack layout",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var tiling *bool
			if cmd.Flags().Changed("tiling") {
				parsed, err := strconv.ParseBool(setLayoutTiling)
				if err != nil {
					return errfmt.Errorf("--tiling takes true or false, got %q", setLayoutTiling)
				}
				tiling = &parsed
			}
			if err := checkSetLayoutMaster(setLayoutMasterPosition, setLayoutMasters, cmd.Flags().Changed("masters")); err != nil {
				return err
			}
			return runSetLayout(setLayoutSession, tiling, setLayoutEqualize,
				setLayoutRotate, setLayoutMasterPosition, setLayoutMasters, setLayoutJSON)
		},
	}
	addSessionFlag(setLayoutCmd, &setLayoutSession)
	setLayoutCmd.Flags().StringVar(&setLayoutTiling, "tiling", "", "Tile the panes automatically: true or false")
	setLayoutCmd.Flags().BoolVar(&setLayoutEqualize, "equalize", false, "Reset the splits: every split to half in BSP, the configured master ratio in master-stack")
	setLayoutCmd.Flags().BoolVar(&setLayoutRotate, "rotate", false, "Flip the axis of the split that holds the focused pane. In master-stack, move the masters between left and top, or right and bottom")
	setLayoutCmd.Flags().StringVar(&setLayoutMasterPosition, "master-position", "", "Side the master panes take: left, right, top, bottom or center")
	setLayoutCmd.Flags().IntVar(&setLayoutMasters, "masters", 0, "How many panes are master panes, 1 to 9")
	addJSONFlag(setLayoutCmd, &setLayoutJSON)
	_ = setLayoutCmd.RegisterFlagCompletionFunc("master-position", fixedCompletions(config.MasterPositions...))
	_ = setLayoutCmd.RegisterFlagCompletionFunc("tiling", fixedCompletions("true", "false"))
	return setLayoutCmd
}

func newListOptionsCommand() *cobra.Command {
	var listOptionsSession string
	var listOptionsSection string
	var listOptionsJSON bool
	var listOptionsSearch string
	listOptionsCmd := &cobra.Command{
		Use:   "list-options [prefix]",
		Short: "List every settable configuration option",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			prefix := ""
			if len(args) > 0 {
				prefix = args[0]
			}
			return runListOptions(listOptionsSession, listOptionsSection, prefix, listOptionsSearch, listOptionsJSON)
		},
	}
	listOptionsCmd.Flags().StringVar(&listOptionsSearch, "search", "", "Fuzzy search the paths, values and descriptions, best match first")
	addSessionFlag(listOptionsCmd, &listOptionsSession)
	listOptionsCmd.Flags().StringVar(&listOptionsSection, "section", "", "Only options in this group, e.g. sidebar or dock")
	addJSONFlag(listOptionsCmd, &listOptionsJSON)
	return listOptionsCmd
}

func newListThemesCommand() *cobra.Command {
	var listThemesSession string
	var listThemesFilter string
	var listThemesJSON bool
	listThemesCmd := &cobra.Command{
		Use:   "list-themes [theme]",
		Short: "List the themes, and describe one",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runListThemes(listThemesSession, name, listThemesFilter, listThemesJSON)
		},
	}
	addSessionFlag(listThemesCmd, &listThemesSession)
	listThemesCmd.Flags().StringVar(&listThemesFilter, "filter", "", "Only ids containing this, e.g. gruvbox")
	addJSONFlag(listThemesCmd, &listThemesJSON)
	return listThemesCmd
}

func newListGlyphsCommand() *cobra.Command {
	var listGlyphsSession string
	var listGlyphsJSON bool
	listGlyphsCmd := &cobra.Command{
		Use:   "list-glyphs [set]",
		Short: "List the glyph sets, and describe one",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runListGlyphs(listGlyphsSession, name, listGlyphsJSON)
		},
	}
	addSessionFlag(listGlyphsCmd, &listGlyphsSession)
	addJSONFlag(listGlyphsCmd, &listGlyphsJSON)
	return listGlyphsCmd
}

func newListDockComponentsCommand() *cobra.Command {
	var listDockComponentsSession string
	var listDockComponentsJSON bool
	listDockComponentsCmd := &cobra.Command{
		Use:   "list-dock-components",
		Short: "List the dock's components and what each one last did",
		RunE: func(_ *cobra.Command, _ []string) error {
			return queryDockComponents(listDockComponentsSession, listDockComponentsJSON)
		},
	}
	addSessionFlag(listDockComponentsCmd, &listDockComponentsSession)
	addJSONFlag(listDockComponentsCmd, &listDockComponentsJSON)
	return listDockComponentsCmd
}

func newListHooksCommand() *cobra.Command {
	var listHooksSession string
	var listHooksEvent string
	var listHooksJSON bool
	listHooksCmd := &cobra.Command{
		Use:   "list-hooks",
		Short: "List the hooks and what each one last did",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runListHooks(listHooksSession, listHooksEvent, listHooksJSON)
		},
	}
	addSessionFlag(listHooksCmd, &listHooksSession)
	listHooksCmd.Flags().StringVar(&listHooksEvent, "event", "", "Only the hooks on this event")
	addJSONFlag(listHooksCmd, &listHooksJSON)
	return listHooksCmd
}

func newRefreshDockCommand() *cobra.Command {
	var refreshDockSession string
	var refreshDockJSON bool
	refreshDockCmd := &cobra.Command{
		Use:   "refresh-dock [component]",
		Short: "Run a dock component again now",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runRefreshDock(refreshDockSession, name, refreshDockJSON)
		},
	}
	addSessionFlag(refreshDockCmd, &refreshDockSession)
	addJSONFlag(refreshDockCmd, &refreshDockJSON)
	return refreshDockCmd
}

func newImportThemeCommand() *cobra.Command {
	var importThemeName string
	var importThemeJSON bool
	importThemeCmd := &cobra.Command{
		Use:   "import-theme <file>",
		Short: "Convert a terminal colour scheme into a tuios theme",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runImportTheme(args[0], importThemeName, importThemeJSON)
		},
	}
	importThemeCmd.Flags().StringVar(&importThemeName, "name", "", "Theme id to write it under (default: the file's name)")
	addJSONFlag(importThemeCmd, &importThemeJSON)
	return importThemeCmd
}

func newWaitForCommand() *cobra.Command {
	var waitForSession string
	var waitForWindow string
	var waitForPattern string
	var waitForUntil string
	var waitForIdle int
	var waitForThread uint64
	var waitForTimeout int
	var waitForAnySession bool
	var waitForSelect string
	var waitForEvery bool
	var waitForJSON bool
	var waitForCommandSeq uint64
	var waitForCommandID string
	var waitForNew bool
	waitForCmd := &cobra.Command{
		Use:   "wait-for <condition> [arguments...]",
		Short: "Block until a condition matches",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && args[0] == "any" {
				return nil
			}
			want := map[string]string{"hold-released": "NAME", "pid": "PID", "file": "PATH", "file-changed": "PATH"}
			if len(args) > 0 && want[args[0]] != "" {
				if len(args) != 2 || args[1] == "" {
					return errfmt.Errorf("%s needs one nonempty argument. Run tuios wait-for %s %s", args[0], args[0], want[args[0]])
				}
				return nil
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		ValidArgs: session.WaitConditionNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("command-id") && (waitForCommandID == "" || waitForWindow == "" || cmd.Flags().Changed("command-seq") || args[0] != "command-finished" && args[0] != "any") {
				return errors.New("give --command-id with command-finished and --window. Omit --command-seq")
			}
			switch args[0] {
			case "any":
				return runWaitAny(cmd, args[1:], waitForTimeout, waitForJSON)
			case "hold-released":
				return runWaitForHold(args[1], waitForTimeout, waitForJSON)
			case "pid":
				return runWaitForPid(args[1], waitForTimeout, waitForJSON)
			case "file", "file-changed":
				return runWaitForFile(args[0], args[1], waitForPattern, waitForTimeout, waitForJSON)
			}
			var commandSeq *uint64
			if cmd.Flags().Changed("command-seq") {
				commandSeq = &waitForCommandSeq
			}
			return runWaitFor(waitForSession, waitForWindow, args[0], waitForPattern,
				waitForUntil, waitForIdle, waitForThread, waitForTimeout, waitForAnySession, waitForSelect, waitForEvery, waitForJSON, commandSeq, waitForCommandID, waitForNew)
		},
	}
	waitForCmd.Flags().StringVar(&waitForCommandID, "command-id", "", "Wait for this command only. Use the ID from list-windows --json with command-finished and --window")
	waitForCmd.Flags().Uint64Var(&waitForCommandSeq, "command-seq", 0, "For command-finished: match once the pane has finished more than this many commands")
	waitForCmd.Flags().StringVar(&waitForSelect, "select", "", "For agent-state: watch the agent panes a selector matches, in every session. Takes no --session, --window or --any-session")
	waitForCmd.Flags().BoolVar(&waitForEvery, "every", false, "With --select: wait until every matched pane is in one of the --until states, not only the first")
	addSessionFlag(waitForCmd, &waitForSession)
	addWindowFlag(waitForCmd, &waitForWindow, "Target window by name or ID (default: focused, and for agent-state any window)")
	waitForCmd.Flags().StringVar(&waitForPattern, "pattern", "", "Regular expression to match, required by window-output. For file: match it against each line")
	waitForCmd.Flags().BoolVar(&waitForNew, "new", false, "For window-output: match only output written after the wait starts. A screen redraw counts as new output")
	waitForCmd.Flags().StringVar(&waitForUntil, "until", "", "Agent state(s) to wait for, comma-separated, required by agent-state")
	waitForCmd.Flags().IntVar(&waitForIdle, "idle", 0, "Milliseconds of silence that count as idle, for window-idle (default: 500)")
	waitForCmd.Flags().Uint64Var(&waitForThread, "thread", 0, "Only match a message in this thread, for agent-message. Pass any message id in it")
	waitForCmd.Flags().IntVar(&waitForTimeout, "timeout", 30000, "Milliseconds to wait before giving up")
	waitForCmd.Flags().BoolVar(&waitForAnySession, "any-session", false, "For agent-state: watch every session on the daemon. Takes no --session or --window")
	addJSONFlag(waitForCmd, &waitForJSON)
	return waitForCmd
}

func newSetSessionNameCommand() *cobra.Command {
	var setSessionNameSession string
	setSessionNameCmd := &cobra.Command{
		Use:   "set-session-name [name]",
		Short: "Set a session's display name",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			return runSetSessionName(setSessionNameSession, name)
		},
	}
	addSessionFlag(setSessionNameCmd, &setSessionNameSession)
	return setSessionNameCmd
}

func newRenameSessionCommand() *cobra.Command {
	var renameSessionSession string
	renameSessionCmd := &cobra.Command{
		Use:   "rename-session [session] <new-name>",
		Short: "Rename a session",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			target, name := renameSessionSession, args[len(args)-1]
			if len(args) == 2 {
				target = args[0]
			}
			return runRenameSession(target, name)
		},
	}
	addSessionFlag(renameSessionCmd, &renameSessionSession, "Session to rename (default: the session of this pane)")
	return renameSessionCmd
}

func newSetSessionAccentCommand() *cobra.Command {
	var setSessionAccentSession string
	setSessionAccentCmd := &cobra.Command{
		Use:   "set-session-accent [accent]",
		Short: "Set a session's accent",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			accent := ""
			if len(args) > 0 {
				accent = args[0]
			}
			return runSetSessionAccent(setSessionAccentSession, accent)
		},
	}
	addSessionFlag(setSessionAccentCmd, &setSessionAccentSession)
	return setSessionAccentCmd
}

func newSetSessionSpaceCommand() *cobra.Command {
	var setSessionSpaceSession string
	var setSessionSpaceGlobal bool
	setSessionSpaceCmd := &cobra.Command{
		Use:   "set-session-space [space]",
		Short: "File a session under a space, or mark it global",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			space := ""
			if len(args) > 0 {
				space = args[0]
			}
			var global *bool
			if cmd.Flags().Changed("global") {
				global = &setSessionSpaceGlobal
			}
			return runSetSessionSpace(setSessionSpaceSession, space, global)
		},
	}
	addSessionFlag(setSessionSpaceCmd, &setSessionSpaceSession)
	setSessionSpaceCmd.Flags().BoolVar(&setSessionSpaceGlobal, "global", false, "Mark the session global. Use --global=false to take the mark off")
	return setSessionSpaceCmd
}

func newSetSessionOrderCommand() *cobra.Command {
	setSessionOrderCmd := &cobra.Command{
		Use:               "set-session-order <session>...",
		Short:             "Put the sessions in an order every client lists",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completeSessionNames,
		RunE: func(_ *cobra.Command, args []string) error {
			return runSetSessionOrder(args)
		},
	}
	return setSessionOrderCmd
}

func newSetWorkspaceNameCommand() *cobra.Command {
	var setWorkspaceNameSession string
	setWorkspaceNameCmd := &cobra.Command{
		Use:   "set-workspace-name <workspace> [name]",
		Short: "Name a workspace",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			workspace, err := strconv.Atoi(args[0])
			if err != nil {
				return errfmt.Errorf("workspace must be a number, got %q", args[0])
			}
			name := ""
			if len(args) > 1 {
				name = args[1]
			}
			return runSetWorkspaceName(setWorkspaceNameSession, workspace, name)
		},
	}
	addSessionFlag(setWorkspaceNameCmd, &setWorkspaceNameSession)
	return setWorkspaceNameCmd
}

func newSetWorkspaceAccentCommand() *cobra.Command {
	var setWorkspaceAccentSession string
	setWorkspaceAccentCmd := &cobra.Command{
		Use:   "set-workspace-accent <workspace> [accent]",
		Short: "Set the colour of a workspace's tab",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			workspace, err := strconv.Atoi(args[0])
			if err != nil {
				return errfmt.Errorf("workspace must be a number, got %q", args[0])
			}
			accent := ""
			if len(args) > 1 {
				accent = args[1]
			}
			return runSetWorkspaceAccent(setWorkspaceAccentSession, workspace, accent)
		},
	}
	addSessionFlag(setWorkspaceAccentCmd, &setWorkspaceAccentSession)
	return setWorkspaceAccentCmd
}

func newLogsCommand() *cobra.Command {
	var logsCount int
	var logsClear bool
	var logsFollow bool
	logsCmd := &cobra.Command{
		Use:   "logs",
		Short: "Show the daemon log",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if all, _ := cmd.Flags().GetBool("all"); all {
				logsCount = 0
			}
			return runGetLogs(logsCount, logsClear, logsFollow)
		},
	}
	logsCmd.Flags().IntVarP(&logsCount, "lines", "n", 50, "Number of log entries to show (0 or --all for all)")
	logsCmd.Flags().BoolVar(&logsClear, "clear", false, "Clear logs after viewing")
	logsCmd.Flags().BoolVarP(&logsFollow, "follow", "f", false, "Follow logs (continuously show new entries)")
	logsCmd.Flags().Bool("all", false, "Show all log entries")
	return logsCmd
}

func newListWindowsCommand() *cobra.Command {
	var listWindowsSession string
	var listWindowsJSON bool
	var listWindowsAll, listWindowsAllHosts, listWindowsRail, listWindowsForeground bool
	var listWindowsText int
	var listWindowsWait time.Duration
	listWindowsCmd := &cobra.Command{
		Use:   "list-windows",
		Short: "List the panes in a session",
		RunE: func(_ *cobra.Command, _ []string) error {
			if listWindowsAll || listWindowsAllHosts || listWindowsText > 0 {
				return runListAllWindows(listWindowsSession, listWindowsAll, listWindowsAllHosts, listWindowsForeground, listWindowsText, listWindowsWait, listWindowsJSON)
			}
			return queryWindows(listWindowsSession, listWindowsJSON, listWindowsRail, listWindowsForeground)
		},
	}
	addSessionFlag(listWindowsCmd, &listWindowsSession)
	addJSONFlag(listWindowsCmd, &listWindowsJSON)
	listWindowsCmd.Flags().BoolVar(&listWindowsAll, "all", false, "List the panes of every session on this machine, one row each")
	listWindowsCmd.Flags().BoolVar(&listWindowsAllHosts, "all-hosts", false, "Also list the panes of every session on each host in [hosts]")
	addHostsWaitFlag(listWindowsCmd, &listWindowsWait)
	listWindowsCmd.Flags().BoolVar(&listWindowsRail, "rail", false, "Include the sidebar pane for one session. This has no effect with --all, --all-hosts or a positive --text count")
	listWindowsCmd.Flags().BoolVar(&listWindowsForeground, "foreground", false, "Read what holds each pane's terminal: foreground_state (shell, program or unknown) and the processes in the foreground, in --json")
	listWindowsCmd.Flags().IntVar(&listWindowsText, "text", 0, fmt.Sprintf("Add the last N lines of each pane's screen, up to %d. capture-pane's grants apply", maxListText))
	return listWindowsCmd
}

func newGetWindowCommand() *cobra.Command {
	var getWindowSession string
	var getWindowJSON bool
	getWindowCmd := &cobra.Command{
		Use:   "get-window [id-or-name]",
		Short: "Show the details of a pane",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return queryWindow(getWindowSession, args, getWindowJSON)
		},
	}
	addSessionFlag(getWindowCmd, &getWindowSession)
	addJSONFlag(getWindowCmd, &getWindowJSON)
	return getWindowCmd
}

func newSessionInfoCommand() *cobra.Command {
	var sessionInfoSession string
	var sessionInfoJSON bool
	sessionInfoCmd := &cobra.Command{
		Use:   "session-info",
		Short: "Show the current session",
		RunE: func(_ *cobra.Command, _ []string) error {
			return querySession(sessionInfoSession, sessionInfoJSON)
		},
	}
	addSessionFlag(sessionInfoCmd, &sessionInfoSession)
	addJSONFlag(sessionInfoCmd, &sessionInfoJSON)
	return sessionInfoCmd
}

func newListVerbsCommand() *cobra.Command {
	var listVerbsJSON bool
	listVerbsCmd := &cobra.Command{
		Use:   "list-verbs [verb]",
		Short: "List the control-protocol verbs the daemon supports",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			verb := ""
			if len(args) > 0 {
				verb = args[0]
			}
			return runListVerbs(verb, listVerbsJSON)
		},
	}
	addJSONFlag(listVerbsCmd, &listVerbsJSON)
	return listVerbsCmd
}

func newListAgentsCommand() *cobra.Command {
	var listAgentsSession string
	var listAgentsAll bool
	var listAgentsJSON bool
	var listAgentsAllHosts bool
	var listAgentsAllSessions bool
	var listAgentsHost string
	var listAgentsWait time.Duration
	var listAgentsSelect, listAgentsFields string
	listAgentsCmd := &cobra.Command{
		Use:   "list-agents",
		Short: "List the agent panes in a session and what each is doing",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var fields agentFields
			if cmd.Flags().Changed("fields") {
				var err error
				fields, err = parseAgentFields(listAgentsFields, listAgentsJSON)
				if err != nil {
					return err
				}
			}
			if listAgentsAllHosts || listAgentsHost != "" {
				if listAgentsSession != "" {
					return errfmt.Errorf("--session names one machine's session, so it cannot be used with --all-hosts or --host. Every session on each host is listed, and each row names its session")
				}
				return runListAgentsAllHosts(listAgentsHost, listAgentsWait, listAgentsAll, listAgentsSelect, listAgentsJSON, fields)
			}
			if listAgentsAllSessions && listAgentsSession != "" {
				return errfmt.Errorf("--all-sessions lists every session, so it takes no --session")
			}
			return runListAgents(listAgentsSession, listAgentsAll, listAgentsAllSessions, listAgentsSelect, listAgentsJSON, fields)
		},
	}
	listAgentsCmd.Flags().StringVar(&listAgentsSelect, "select", "", "Only the panes a selector matches, in every session unless --session is given: space-separated key:value terms, such as 'harness:codex state:idle'")
	listAgentsCmd.Flags().BoolVar(&listAgentsAllSessions, "all-sessions", false, "List the agents of every session on this machine")
	addSessionFlag(listAgentsCmd, &listAgentsSession)
	listAgentsCmd.Flags().BoolVar(&listAgentsAll, "all", false, "List every window, not just the panes identified as agents")
	addJSONFlag(listAgentsCmd, &listAgentsJSON)
	listAgentsCmd.Flags().StringVar(&listAgentsFields, "fields", "", "With --json, show only these fields in each agent row. Separate names with commas")
	listAgentsCmd.Flags().BoolVar(&listAgentsAllHosts, "all-hosts", false, "List agents on this machine and on every host in the [hosts] config table")
	addHostsWaitFlag(listAgentsCmd, &listAgentsWait)
	listAgentsCmd.Flags().StringVar(&listAgentsHost, "host", "", "List agents on one host by name (\"local\" means this machine)")
	return listAgentsCmd
}

func newSendAgentMessageCommand() *cobra.Command {
	var sendMsgSession, requestID string
	var sendMsgTo string
	var sendMsgFrom string
	var sendMsgSubject string
	var sendMsgReplyTo uint64
	var sendMsgAttach []string
	var sendMsgJSON bool
	var sendMsgSelect, sendMsgConfirm string
	var sendMsgYes bool
	sendAgentMessageCmd := &cobra.Command{
		Use:   "send-agent-message <text>",
		Short: "Leave a message for another agent, or post a notice to the session",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			sendMsgFrom = senderPane(sendMsgFrom)
			if sendMsgSelect != "" {
				if sendMsgTo != "" || sendMsgSession != "" || sendMsgReplyTo != 0 {
					return errfmt.Errorf("--select names the recipients in every session, so it takes no --window, --session or --reply-to")
				}
				return runSendAgentMessageSelect(sendMsgSelect, sendMsgFrom, sendMsgSubject, args[0], sendMsgAttach,
					stdinConfirm(sendMsgYes, sendMsgConfirm), sendMsgJSON)
			}
			if sendMsgYes || sendMsgConfirm != "" {
				return errfmt.Errorf("--yes and --confirm go with --select")
			}
			return runSendAgentMessage(requestID, sendMsgSession, sendMsgTo, sendMsgFrom,
				sendMsgSubject, args[0], sendMsgReplyTo, sendMsgAttach, sendMsgJSON)
		},
	}
	sendAgentMessageCmd.Flags().StringVar(&sendMsgSelect, "select", "", "Send to every agent pane a selector matches, in every session, after showing the set: space-separated key:value terms, such as 'group:fan/add-retry'")
	sendAgentMessageCmd.Flags().BoolVar(&sendMsgYes, "yes", false, "With --select: send to the set without asking")
	sendAgentMessageCmd.Flags().StringVar(&sendMsgConfirm, "confirm", "", "With --select: the token list-agents printed, which sends to exactly the panes it listed")
	addRequestID(sendAgentMessageCmd, &requestID)
	sendAgentMessageCmd.MarkFlagsMutuallyExclusive("request-id", "select")
	addSessionFlag(sendAgentMessageCmd, &sendMsgSession)
	addWindowFlag(sendAgentMessageCmd, &sendMsgTo, "Recipient window by name or ID (default: post a session-wide notice)")
	sendAgentMessageCmd.Flags().StringVar(&sendMsgFrom, "from", "", "The sending window (default: this pane, $TUIOS_PANE_ID)")
	sendAgentMessageCmd.Flags().StringVar(&sendMsgSubject, "subject", "", "One-line summary, at most 120 characters")
	sendAgentMessageCmd.Flags().Uint64Var(&sendMsgReplyTo, "reply-to", 0, "Answer this message id. The reply joins that message's thread")
	sendAgentMessageCmd.Flags().StringArrayVar(&sendMsgAttach, "attach", nil, "Absolute path to a file to reference. Repeatable, at most 8")
	addJSONFlag(sendAgentMessageCmd, &sendMsgJSON)
	return sendAgentMessageCmd
}

func newReadAgentMessagesCommand() *cobra.Command {
	var readMsgSession string
	var readMsgTo string
	var readMsgUnread bool
	var readMsgNotices bool
	var readMsgPeek bool
	var readMsgThread uint64
	var readMsgLimit int
	var readMsgJSON bool
	var readMsgSent bool
	var readMsgArchive bool
	readAgentMessagesCmd := &cobra.Command{
		Use:   "read-agent-messages",
		Short: "Read the messages agents have left in this session",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if readMsgSent {
				if readMsgSession != "" || readMsgUnread || readMsgNotices || readMsgPeek || readMsgThread != 0 || readMsgArchive {
					return errors.New("--sent reads the mail -w sent in every session, so it takes no -s, --unread, --notices, --peek, --thread or --archive")
				}
				return runReadSentMessages(senderPane(readMsgTo), readMsgLimit, readMsgJSON)
			}
			if readMsgArchive && (readMsgSent || readMsgUnread || readMsgNotices) {
				return errors.New("--archive reads the mail the ring dropped and marks nothing, so it takes no --sent, --unread or --notices")
			}
			return runReadAgentMessages(readMsgSession, readMsgTo, readMsgUnread,
				readMsgNotices, readMsgPeek || readMsgArchive, readMsgThread, readMsgLimit, readMsgJSON, readMsgArchive)
		},
	}
	addSessionFlag(readAgentMessagesCmd, &readMsgSession)
	addWindowFlag(readAgentMessagesCmd, &readMsgTo, "Read this window's inbox, normally \"$TUIOS_PANE_ID\"")
	readAgentMessagesCmd.Flags().BoolVar(&readMsgUnread, "unread", false, "Only messages nobody has read yet")
	readAgentMessagesCmd.Flags().BoolVar(&readMsgNotices, "notices", false, "Include session-wide notices in an inbox read")
	readAgentMessagesCmd.Flags().BoolVar(&readMsgPeek, "peek", false, "Read without marking anything read")
	readAgentMessagesCmd.Flags().Uint64Var(&readMsgThread, "thread", 0, "Only the messages in one thread. Pass any message id in it")
	readAgentMessagesCmd.Flags().IntVar(&readMsgLimit, "limit", 0, "Return at most this many, newest last (default 20)")
	addJSONFlag(readAgentMessagesCmd, &readMsgJSON)
	readAgentMessagesCmd.Flags().BoolVar(&readMsgSent, "sent", false, "The mail -w sent, and whether each was seen or read. Marks nothing")
	readAgentMessagesCmd.Flags().BoolVar(&readMsgArchive, "archive", false, "The mail the session's ring dropped, from the mail archive. Marks nothing")
	return readAgentMessagesCmd
}

func newAskAgentCommand() *cobra.Command {
	var askSession string
	var askWindow string
	var askFrom string
	var askReadyTimeout int
	var askSettle int
	var askTimeout int
	var askLines int
	var askStallTimeout int
	var askForce bool
	var askAllowBlocked bool
	var askJSON bool
	var askSelect, askConfirm string
	var askYes bool
	askAgentCmd := &cobra.Command{
		Use:   "ask-agent <text>",
		Short: "Ask another agent a question and wait for its answer",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			askFrom = senderPane(askFrom)
			if askSelect != "" {
				if askWindow != "" || askSession != "" {
					return errfmt.Errorf("--select names the agents in every session, so it takes no --window or --session")
				}
				return runAskAgentSelect(askSelect, askFrom, args[0], askReadyTimeout, askSettle, askTimeout, askLines,
					askStallTimeout, askForce, askAllowBlocked, stdinConfirm(askYes, askConfirm), askJSON)
			}
			if askYes || askConfirm != "" {
				return errfmt.Errorf("--yes and --confirm go with --select")
			}
			return runAskAgent(askSession, askWindow, askFrom, args[0],
				askReadyTimeout, askSettle, askTimeout, askLines, askStallTimeout, askForce, askAllowBlocked, askJSON)
		},
	}
	askAgentCmd.Flags().StringVar(&askSelect, "select", "", "Ask every agent pane a selector matches, at once and in every session, after showing the set: space-separated key:value terms")
	askAgentCmd.Flags().BoolVar(&askYes, "yes", false, "With --select: ask the set without asking you first")
	askAgentCmd.Flags().StringVar(&askConfirm, "confirm", "", "With --select: the token list-agents printed, which asks exactly the panes it listed")
	addSessionFlag(askAgentCmd, &askSession)
	addWindowFlag(askAgentCmd, &askWindow, "The agent to ask, by name or ID. list-agents finds it")
	askAgentCmd.Flags().StringVar(&askFrom, "from", "", "The asking window (default: this pane, $TUIOS_PANE_ID). Outside a pane, without it there is no loop detection")
	askAgentCmd.Flags().IntVar(&askReadyTimeout, "ready-timeout", 0, "Milliseconds to wait for the target to stop working (default 30000)")
	askAgentCmd.Flags().IntVar(&askSettle, "settle", 0, "Milliseconds of silence that count as finished, for a pane that reports no state (default 2000)")
	askAgentCmd.Flags().IntVar(&askTimeout, "timeout", 0, "Milliseconds to wait for the answer overall (default 300000)")
	askAgentCmd.Flags().IntVar(&askLines, "lines", 0, "Cap the reply to this many lines (default 200)")
	askAgentCmd.Flags().IntVar(&askStallTimeout, "stall-timeout", 0, "Milliseconds after Enter for the target to show it took the question before prompt_stalled (default 5000)")
	askAgentCmd.Flags().BoolVar(&askForce, "force", false, "Send without waiting for the target to be ready (a target on needs_input is still refused)")
	askAgentCmd.Flags().BoolVar(&askAllowBlocked, "allow-blocked", false, "Type at a target on needs_input. The text answers its prompt, so read it with capture-pane first")
	addJSONFlag(askAgentCmd, &askJSON)
	return askAgentCmd
}

func newUpdateCommand() *cobra.Command {
	var updateCheck, updatePre bool
	updateCmd := &cobra.Command{
		Use:   "update",
		Short: "Install the newest release over this binary",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runUpdate(updateOptions{check: updateCheck, prerelease: updatePre})
		},
	}
	updateCmd.Flags().BoolVar(&updateCheck, "check", false, "Report what would be installed and change nothing")
	updateCmd.Flags().BoolVar(&updatePre, "pre", false, "Count a prerelease as the newest release")
	return updateCmd
}

func newHostsCommand() *cobra.Command {
	var hostsJSON bool
	hostsCmd := &cobra.Command{
		Use:   "hosts",
		Short: "List the machines in the [hosts] config table and the state of each link",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runListHosts(hostsJSON)
		},
	}
	addJSONFlag(hostsCmd, &hostsJSON)
	hostsCmd.AddCommand(newHostsSubcommands()...)
	hostsCmd.AddCommand(newHostSwitchCommands()...)
	return hostsCmd
}

func newStdioProxyCommand() *cobra.Command {
	stdioProxyCmd := &cobra.Command{
		Use:    "stdio-proxy",
		Short:  "Connect stdin and stdout to this machine's daemon socket",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			startPprofServer()
			if err := startCPUProfile(); err != nil {
				return err
			}
			defer stopCPUProfile()
			return runStdioProxy(stdioProxyAs, stdioProxyPair)
		},
	}
	stdioProxyCmd.Flags().StringVar(&stdioProxyAs, "as", "", "Name of the machine the link comes from, for its link policy. Overrides the name that machine gives")
	stdioProxyCmd.Flags().StringVar(&stdioProxyPair, "pair", "", "Pair id that tuios pair wrote in the [hosts] table of the --as name")
	return stdioProxyCmd
}
