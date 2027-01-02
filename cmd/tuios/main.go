// Package main implements TUIOS, the Terminal UI Operating System.
// TUIOS is a terminal-based window manager that provides a modern interface
// for managing multiple terminal sessions with workspace support, tiling modes,
// and comprehensive keyboard/mouse interactions.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/cliflags"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/fang"
	"github.com/Gaurav-Gosain/tuios/internal/handover"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/loginenv"
	"github.com/Gaurav-Gosain/tuios/internal/procsetup"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/spf13/cobra"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
	builtBy = "unknown"
)

var (
	debugMode      bool
	serverName     string
	cpuProfile     string
	pprofAddr      string
	listThemes     bool
	previewTheme   string
	skillTopic     string
	standaloneMode bool
	interfaceFlags cliflags.Interface
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == herdrplugin.ReaperArg {
		os.Exit(herdrplugin.RunReaper(os.Args[2:]))
	}
	if isDaemonAppLauncher() {
		os.Exit(runDaemonAppLauncher())
	}
	applyBuildIdentity()
	handover.Take(session.HandoverVersion)
	procsetup.Setup(procsetup.Options{Reaper: procsetup.Reaper(), Releases: updateReleases{}})

	if err := serverscope.ApplyEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "tuios: %v.\n", err)
		os.Exit(1)
	}

	if isTmuxName(os.Args[0]) {
		os.Exit(runAsTmux(os.Args[1:]))
	}
	if isAskpassName(os.Args[0]) {
		os.Exit(runAsAskpass(os.Args[1:]))
	}
	if isHerdrName(os.Args[0]) {
		os.Exit(runAsHerdr(os.Args[1:]))
	}

	daemonclient.HostCallGuard = refuseAgentCallHere
	if len(os.Args) == 2 && os.Args[1] == "rex-blocks" {
		if err := runRexBlocks(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	deferLongRun = true
	pendingLongRun = nil
	_, fast := fastPathTarget(os.Args[1:])
	rootCmd := selectRootCommand(os.Args[1:])
	rootCmd.SetArgs(skillArgs(rootCmd, os.Args[1:]))

	var cmdErr error
	interceptErrors(rootCmd, &cmdErr)

	ver := version
	if !fast {
		ver = versionReport()
	}
	if err := fang.Execute(
		context.Background(),
		rootCmd,
		fang.WithVersion(ver),
		fang.WithErrorHandler(diagnosticErrorHandler),
		fang.WithBeforeHelp(applyCmdDoc),
	); err != nil {
		var coded interface{ ExitStatus() int }
		if errors.As(err, &coded) {
			os.Exit(coded.ExitStatus())
		}
		os.Exit(1)
	}
	run := pendingLongRun
	pendingLongRun = nil
	rootCmd = nil
	ranCommand = nil
	attachCommand = nil
	if cmdErr == nil && run != nil {
		cmdErr = run()
	}
	if code := exitStatus(cmdErr); code != 0 {
		os.Exit(code)
	}
}

var (
	deferLongRun   bool
	pendingLongRun func() error
)

func scheduleLongRun(fn func() error) error {
	if !deferLongRun {
		return fn()
	}
	snapshotCarriedFlags()
	pendingLongRun = fn
	return nil
}

func fastPathSimpleCommand(target string) *cobra.Command {
	switch target {
	case "ls":
		return newLsCommand()
	case "list-windows":
		return newListWindowsCommand()
	case "list-clients":
		return newListClientsCommand()
	case "list-workspaces":
		return newListWorkspacesCommand()
	case "list-agents":
		return newListAgentsCommand()
	case "capture-pane":
		return newCapturePaneCommand()
	case "send-text":
		return newSendTextCommand()
	case "send-keys":
		return newSendKeysCommand()
	case "new-window":
		return newNewWindowCommand()
	case "close-window":
		return newCloseWindowCommand()
	case "focus-window":
		return newFocusWindowCommand()
	case "move-window":
		return newMoveWindowCommand()
	case "set-window":
		return newSetWindowCommand()
	case "select-workspace":
		return newSelectWorkspaceCommand()
	case "set-layout":
		return newSetLayoutCommand()
	case "get-window":
		return newGetWindowCommand()
	case "session-info":
		return newSessionInfoCommand()
	case "kill-session":
		return newKillSessionCommand()
	case "kill-server":
		return newKillDaemonCommand()
	case "start-server":
		return newStartDaemonCommand()
	case "send-agent-message":
		return newSendAgentMessageCommand()
	case "read-agent-messages":
		return newReadAgentMessagesCommand()
	case "set-agent-state":
		return newSetAgentStateCommand()
	case "get-agent-state":
		return newGetAgentStateCommand()
	case "wait-for":
		return newWaitForCommand()
	case "agent-hook":
		return newAgentHookCommand()
	case "agent-statusline":
		return newAgentStatusLineCommand()
	case "whoami":
		return newWhoamiCommand()
	case "status":
		return newStatusCommand()
	default:
		return nil
	}
}

func selectRootCommand(args []string) *cobra.Command {
	target, ok := fastPathTarget(args)
	if !ok {
		return newRootCommand()
	}
	rootCmd := newRootCommandBase()
	switch target {
	case "daemon":
		rootCmd.AddCommand(newDaemonCommand())
	case "attach":
		attachCmd := newAttachCommand()
		registerInterfaceFlags(attachCmd)
		rootCmd.AddCommand(attachCmd)
	case "new":
		attachCmd := newAttachCommand()
		newCmd := newNewCommand()
		registerInterfaceFlags(attachCmd, newCmd)
		rootCmd.AddCommand(newCmd)
	case "":
		attachCmd := newAttachCommand()
		registerInterfaceFlags(rootCmd, attachCmd)
	default:
		sub := fastPathSimpleCommand(target)
		if sub == nil {
			return newRootCommand()
		}
		rootCmd.AddCommand(sub)
	}
	rejectUnknownSubcommands(rootCmd)
	refuseUnreadArgs(rootCmd)
	return rootCmd
}

func fastPathTarget(args []string) (string, bool) {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-h" || a == "--help" || a == "-v" || a == "--version" || a == "help" || strings.HasPrefix(a, "__complete") || a == "--skill" || strings.HasPrefix(a, "--skill=") {
			return "", false
		}
	}
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--" {
			return "", false
		}
		if !strings.HasPrefix(a, "-") {
			switch a {
			case "daemon":
				return "daemon", true
			case "attach", "a":
				return "attach", true
			case "new", "n":
				return "new", true
			case "ls", "list-sessions":
				return "ls", true
			case "list-windows", "list-clients", "list-workspaces", "list-agents",
				"capture-pane", "send-text", "send-keys", "new-window", "close-window",
				"focus-window", "move-window", "set-window", "select-workspace", "set-layout",
				"get-window", "session-info", "kill-session", "kill-server", "start-server",
				"send-agent-message", "read-agent-messages", "set-agent-state", "get-agent-state",
				"wait-for", "agent-hook", "agent-statusline", "whoami", "status":
				return a, true
			default:
				return "", false
			}
		}
		if strings.Contains(a, "=") {
			i++
			continue
		}
		switch a {
		case "--debug", "--standalone", "--list-themes":
			i++
		case "--server", "--cpuprofile", "--pprof", "--preview-theme":
			i += 2
		default:
			return "", false
		}
	}
	return "", true
}

func newRootCommand() *cobra.Command {
	rootCmd := newRootCommandBase()

	sshCmd := newSSHCommand()

	configCmd := newConfigCommand()

	keybindsCmd := newKeybindsCommand()

	tapeCmd := &cobra.Command{
		Use:   "tape",
		Short: "Run and manage tape scripts",
	}

	tapePlayCmd := &cobra.Command{
		Use:   "play <file.tape>",
		Short: "Run a tape file in interactive mode",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			startPprofServer()
			if err := startCPUProfile(); err != nil {
				return err
			}
			defer stopCPUProfile()
			return runTapeInteractive(args[0])
		},
	}

	tapeValidateCmd := &cobra.Command{
		Use:   "validate <file.tape>",
		Short: "Validate a tape file without running it",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return validateTapeFile(args[0])
		},
	}

	var tapeListJSON bool
	tapeListCmd := &cobra.Command{
		Use:   "list",
		Short: "List all saved tape recordings",
		RunE: func(_ *cobra.Command, _ []string) error {
			return listTapeFiles(tapeListJSON)
		},
	}
	addJSONFlag(tapeListCmd, &tapeListJSON)

	tapeDirCmd := &cobra.Command{
		Use:   "dir",
		Short: "Print the folder of the tape recordings",
		RunE: func(_ *cobra.Command, _ []string) error {
			return showTapeDirectory()
		},
	}

	tapeDeleteCmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a tape recording",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return deleteTapeFile(args[0])
		},
	}

	tapeShowCmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Print the contents of a tape file",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return showTapeFile(args[0])
		},
	}

	tapeCmd.AddCommand(tapePlayCmd, tapeValidateCmd, tapeListCmd, tapeDirCmd, tapeDeleteCmd, tapeShowCmd)

	attachCmd := newAttachCommand()

	newCmd := newNewCommand()

	lsCmd := newLsCommand()

	listClientsCmd := newListClientsCommand()

	killSessionCmd := newKillSessionCommand()

	resurrectCmd := newResurrectCommand()

	startDaemonCmd := newStartDaemonCommand()

	daemonCmd := newDaemonCommand()

	killDaemonCmd := newKillDaemonCommand()

	sendKeysCmd := newSendKeysCommand()

	capturePaneCmd := newCapturePaneCommand()

	screenshotCmd := newScreenshotCommand()

	var runCommandSession string
	var runCommandList bool
	var runCommandJSON bool
	runCommandCmd := &cobra.Command{
		Use:   "run-command <command> [args...]",
		Short: "Run a tape command in a running session",
		Args:  cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			if runCommandList {
				listAvailableCommands()
				return nil
			}
			if len(args) == 0 {
				return errfmt.Errorf("command name required (use --list to see available commands)")
			}
			return runCommand(runCommandSession, args[0], args[1:], runCommandJSON)
		},
	}
	addSessionFlag(runCommandCmd, &runCommandSession)
	runCommandCmd.Flags().BoolVar(&runCommandList, "list", false, "List all available commands")
	addJSONFlag(runCommandCmd, &runCommandJSON, "Output result as JSON (for scripting)")

	runCommandCmd.ValidArgsFunction = func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return getRunCommandCompletions(toComplete), cobra.ShellCompDirectiveNoFileComp
		}
		return getRunCommandArgCompletions(args[0], len(args), toComplete), cobra.ShellCompDirectiveNoFileComp
	}

	var setConfigSession string
	var setConfigJSON bool
	var setConfigNoSave bool
	setConfigCmd := &cobra.Command{
		Use:   "set-config <path> <value>",
		Short: "Set a config option in a running session",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			return runSetConfig(setConfigSession, args[0], args[1], setConfigJSON, setConfigNoSave)
		},
	}
	addSessionFlag(setConfigCmd, &setConfigSession)
	addJSONFlag(setConfigCmd, &setConfigJSON, "Output result as JSON, with applied and the reason when it is false")
	setConfigCmd.Flags().BoolVar(&setConfigNoSave, "no-save", false, "Apply the value and keep it out of the config files until the client exits")

	var getConfigSession string
	var getConfigJSON bool
	getConfigCmd := &cobra.Command{
		Use:   "get-config <path>",
		Short: "Read a config option from a running session",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runGetConfig(getConfigSession, args[0], getConfigJSON)
		},
	}
	addJSONFlag(getConfigCmd, &getConfigJSON, "Output as JSON, with the value's source and default")
	setAgentStateCmd := newSetAgentStateCommand()

	setAgentMetaCmd := newSetAgentMetaCommand()

	setAgentSessionCmd := newSetAgentSessionCommand()

	getAgentStateCmd := newGetAgentStateCommand()

	explainAgentDetectCmd := newExplainAgentDetectCommand()

	explainAgentScreenCmd := newExplainAgentScreenCommand()

	sendTextCmd := newSendTextCommand()

	newWindowCmd := newNewWindowCommand()

	var popupSession string
	var popupWidth string
	var popupHeight string
	var popupDim int
	var popupName string
	var popupCwd string
	var popupWorkspace int
	var popupJSON bool
	var popupWait, popupCapture bool
	var popupTimeout int
	popupCmd := &cobra.Command{
		Use:   "popup -- <command> [args...]",
		Short: "Run a command in a floating pane that closes when it exits",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var dim *config.PopupDim
			if cmd.Flags().Changed("dim") {
				dim = &config.PopupDim{Percent: popupDim}
			}
			return runPopup(popupOptions{
				dim:       dim,
				session:   popupSession,
				name:      popupName,
				cwd:       popupCwd,
				width:     popupWidth,
				height:    popupHeight,
				workspace: popupWorkspace,
				command:   args,
				jsonOut:   popupJSON,
				wait:      popupWait || popupCapture,
				capture:   popupCapture,
				timeout:   popupTimeout,
			})
		},
	}
	popupCmd.Flags().BoolVar(&popupWait, "wait", false, "Wait for the program to exit. With --json, read its status from exit_code")
	popupCmd.Flags().BoolVar(&popupCapture, "capture-stdout", false, "Print the command's standard output here instead of in the popup (implies --wait)")
	popupCmd.Flags().IntVar(&popupTimeout, "timeout", 0, "Set the wait in milliseconds. If you omit --timeout or set it to zero, the client waits up to 24 hours")
	addSessionFlag(popupCmd, &popupSession)
	popupCmd.Flags().StringVar(&popupWidth, "width", "", "Popup width in cells or percent (default: 80%)")
	popupCmd.Flags().StringVar(&popupHeight, "height", "", "Popup height in cells or percent (default: 60%)")
	popupCmd.Flags().IntVar(&popupDim, "dim", 0, "Dim the background by 0 to 90 percent (default: appearance.popup_dim; 0 disables)")
	popupCmd.Flags().StringVar(&popupName, "name", "", "Name for the popup")
	popupCmd.Flags().StringVar(&popupCwd, "cwd", "", "Directory to run the command in (default: the daemon's)")
	popupCmd.Flags().IntVar(&popupWorkspace, "workspace", 0, "Workspace to open the popup on (default: the current one)")
	addJSONFlag(popupCmd, &popupJSON)

	focusWindowCmd := newFocusWindowCommand()

	moveWindowCmd := newMoveWindowCommand()

	setWindowCmd := newSetWindowCommand()

	selectWorkspaceCmd := newSelectWorkspaceCommand()

	listWorkspacesCmd := newListWorkspacesCommand()

	setLayoutCmd := newSetLayoutCommand()

	listOptionsCmd := newListOptionsCommand()

	listThemesCmd := newListThemesCommand()

	listGlyphsCmd := newListGlyphsCommand()

	listDockComponentsCmd := newListDockComponentsCommand()

	listHooksCmd := newListHooksCommand()

	refreshDockCmd := newRefreshDockCommand()

	importThemeCmd := newImportThemeCommand()

	themeCmd := &cobra.Command{
		Use:   "theme",
		Short: "Work with theme files",
	}
	var themeReloadJSON bool
	themeReloadCmd := &cobra.Command{
		Use:   "reload",
		Short: "Read the theme and glyph files again in every client",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runThemeReload(themeReloadJSON)
		},
	}
	addJSONFlag(themeReloadCmd, &themeReloadJSON)
	themeCmd.AddCommand(themeReloadCmd)

	completeThemeID := func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		theme.ReloadCustomThemes()
		return theme.AvailableThemes(), cobra.ShellCompDirectiveNoFileComp
	}
	var themeExportFormat string
	var themeExportFull bool
	themeExportCmd := &cobra.Command{
		Use:               "export [theme]",
		Short:             "Print a theme as a theme file",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeThemeID,
		RunE: func(_ *cobra.Command, args []string) error {
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			return runThemeExport(id, themeExportFormat, themeExportFull)
		},
	}
	themeExportCmd.Flags().StringVar(&themeExportFormat, "format", "tuios", "Output format: tuios, base16 or ghostty")
	themeExportCmd.Flags().BoolVar(&themeExportFull, "full", false, "Write every colour, with no base")
	_ = themeExportCmd.RegisterFlagCompletionFunc("format", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{"tuios", "base16", "ghostty"}, cobra.ShellCompDirectiveNoFileComp
	})
	themeCmd.AddCommand(themeExportCmd)

	themeShareCmd := &cobra.Command{
		Use:               "share <theme>",
		Short:             "Print a theme as one line to paste in a message",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeThemeID,
		RunE: func(_ *cobra.Command, args []string) error {
			line, err := theme.ShareString(args[0])
			if err != nil {
				return err
			}
			fmt.Println(line)
			return nil
		},
	}
	themeCmd.AddCommand(themeShareCmd)

	waitForCmd := newWaitForCommand()

	setSessionNameCmd := newSetSessionNameCommand()

	renameSessionCmd := newRenameSessionCommand()

	setSessionAccentCmd := newSetSessionAccentCommand()

	setSessionSpaceCmd := newSetSessionSpaceCommand()

	setSessionOrderCmd := newSetSessionOrderCommand()

	setWorkspaceNameCmd := newSetWorkspaceNameCommand()
	setWorkspaceAccentCmd := newSetWorkspaceAccentCommand()

	addSessionFlag(getConfigCmd, &getConfigSession)
	getConfigCmd.ValidArgsFunction = func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return getConfigPathCompletions(toComplete), cobra.ShellCompDirectiveNoFileComp
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	setConfigCmd.ValidArgsFunction = func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return getConfigPathCompletions(toComplete), cobra.ShellCompDirectiveNoFileComp
		}
		if len(args) == 1 {
			return getConfigValueCompletions(args[0], toComplete), cobra.ShellCompDirectiveNoFileComp
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var tapeExecSession string
	var tapeExecTimeout time.Duration
	tapeExecCmd := &cobra.Command{
		Use:   "exec <file.tape>",
		Short: "Run a tape file in a running session",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runTapeExec(tapeExecSession, args[0], tapeExecTimeout)
		},
	}
	addSessionFlag(tapeExecCmd, &tapeExecSession)
	tapeExecCmd.Flags().DurationVar(&tapeExecTimeout, "timeout", 30*time.Minute, "How long to wait for the tape to end")

	tapeCmd.AddCommand(tapeExecCmd)

	logsCmd := newLogsCommand()

	listWindowsCmd := newListWindowsCommand()

	getWindowCmd := newGetWindowCommand()

	sessionInfoCmd := newSessionInfoCommand()

	listVerbsCmd := newListVerbsCommand()

	layoutCmd := &cobra.Command{
		Use:   "layout",
		Short: "Manage layout templates",
	}
	var layoutListJSON, layoutExportJSON bool
	layoutListCmd := &cobra.Command{
		Use:   "list",
		Short: "List saved layout templates",
		RunE: func(_ *cobra.Command, _ []string) error {
			templates, err := app.LoadLayoutTemplates()
			if err != nil {
				return err
			}
			if layoutListJSON {
				type layoutRow struct {
					Name      string    `json:"name"`
					Windows   int       `json:"windows"`
					Tiled     bool      `json:"tiled"`
					CreatedAt time.Time `json:"created_at"`
				}
				rows := make([]layoutRow, 0, len(templates))
				for _, t := range templates {
					rows = append(rows, layoutRow{Name: t.Name, Windows: len(t.Windows), Tiled: t.AutoTiling, CreatedAt: t.CreatedAt})
				}
				return printJSON(rows)
			}
			if len(templates) == 0 {
				fmt.Println(layoutSaveHint(loadKeybindConfig()))
				return nil
			}
			for _, t := range templates {
				windows := len(t.Windows)
				tiling := "free-float"
				if t.AutoTiling {
					tiling = "tiled"
				}
				fmt.Printf("  %-20s  %d windows  %s  %s\n", t.Name, windows, tiling, t.CreatedAt.Format("2006-01-02 15:04"))
			}
			return nil
		},
	}
	layoutDeleteCmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a layout template",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if _, err := findLayoutTemplate(args[0]); err != nil {
				return err
			}
			if err := app.DeleteLayoutTemplate(args[0]); err != nil {
				return err
			}
			fmt.Printf("Deleted layout '%s'\n", args[0])
			return nil
		},
	}
	layoutDirCmd := &cobra.Command{
		Use:   "dir",
		Short: "Print the folder of the layout templates",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Println(app.GetTemplatesDir())
		},
	}
	layoutExportCmd := &cobra.Command{
		Use:   "export <name>",
		Short: "Export a layout template as a tape script",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			t, err := findLayoutTemplate(args[0])
			if err != nil {
				return err
			}
			if layoutExportJSON {
				return printJSON(t)
			}
			fmt.Print(app.GenerateTapeScript(t))
			return nil
		},
	}
	addJSONFlag(layoutListCmd, &layoutListJSON)
	addJSONFlag(layoutExportCmd, &layoutExportJSON)
	layoutCmd.AddCommand(layoutListCmd, newLayoutSaveCommand(), newLayoutLoadCommand(), layoutDeleteCmd, layoutDirCmd, layoutExportCmd)

	registerInterfaceFlags(rootCmd, attachCmd, newCmd, sshCmd, tapePlayCmd)

	listAgentsCmd := newListAgentsCommand()

	sendAgentMessageCmd := newSendAgentMessageCommand()

	readAgentMessagesCmd := newReadAgentMessagesCommand()

	askAgentCmd := newAskAgentCommand()

	updateCmd := newUpdateCommand()

	hostsCmd := newHostsCommand()

	stdioProxyCmd := newStdioProxyCommand()

	rootCmd.AddCommand(sshCmd, configCmd, newLookCommand(), keybindsCmd, newActionsCommand(), tapeCmd, layoutCmd, updateCmd)
	rootCmd.AddCommand(attachCmd, newCmd, lsCmd, listClientsCmd, killSessionCmd, resurrectCmd)
	rootCmd.AddCommand(newSwitchSessionCmd())
	rootCmd.AddCommand(newDetachClientCmd())
	rootCmd.AddCommand(newSSHAgentPathCmd())
	rootCmd.AddCommand(newDisplayEnvCmd())
	rootCmd.AddCommand(newKeepAwakeCmd())
	rootCmd.AddCommand(newHoldCommand())
	rootCmd.AddCommand(newForwardCmd())
	rootCmd.AddCommand(startDaemonCmd, daemonCmd, killDaemonCmd, newRestartServerCommand(), newDaemonAppCommand())
	rootCmd.AddCommand(sendKeysCmd, runCommandCmd, setConfigCmd, getConfigCmd, logsCmd, capturePaneCmd, screenshotCmd)
	rootCmd.AddCommand(setAgentStateCmd, setAgentMetaCmd, setAgentSessionCmd, newResumeAgentCommand(), getAgentStateCmd, explainAgentDetectCmd, explainAgentScreenCmd)
	rootCmd.AddCommand(newQuotaCommand(), newCrewMapCommand(), listAgentsCmd, sendAgentMessageCmd, readAgentMessagesCmd, askAgentCmd, newListAttentionCommand(),
		newPeekPromptCommand(), newRespondCommand(), newQueueCommand(), newTaskCommand(), newLocateCommand(), newInspectCommand(), newReviewCommand(), newCheckpointCommand(), newShipCommand())
	rootCmd.AddCommand(sendTextCmd, newWindowCmd, waitForCmd, newSubscribeCommand(), newBarStatusCommand(), newRexAttachCommand(), newRexCommand(), newResumeProgramCommand(), newRunCommand(), newAskHumanCommand(), newPromptCommand())
	rootCmd.AddCommand(renameSessionCmd, setSessionNameCmd, setSessionAccentCmd, setSessionSpaceCmd, setSessionOrderCmd, setWorkspaceNameCmd, setWorkspaceAccentCmd, newNoteCommand())
	rootCmd.AddCommand(newLayoutCommands()...)
	rootCmd.AddCommand(newSplitWindowCommand(), popupCmd, focusWindowCmd, moveWindowCmd, setWindowCmd, newSetAgentQuietCommand(), newPiPCommand(), newCallCommand(), newPaneViewCommand(), newRailViewCommand())
	rootCmd.AddCommand(selectWorkspaceCmd, listWorkspacesCmd, setLayoutCmd)
	rootCmd.AddCommand(listWindowsCmd, getWindowCmd, sessionInfoCmd, listVerbsCmd, listOptionsCmd, listThemesCmd, listGlyphsCmd, importThemeCmd, themeCmd)
	rootCmd.AddCommand(listDockComponentsCmd, refreshDockCmd, listHooksCmd)
	rootCmd.AddCommand(hostsCmd, stdioProxyCmd, newGUIBridgeCommand())
	rootCmd.AddCommand(newStashCommand(), newPaneGrantsCommand(), newSetPaneGrantsCommand(), newSetLeadAnswersCommand(), newTrustedReposCommand(), newRequestAccessCommand(), newAccessCommand(), newWhoamiCommand())
	rootCmd.AddCommand(newBufferCommands()...)
	rootCmd.AddCommand(newWorktreeCommand(), newFanCommand(), newStartAgentCommand(), newDelegateCommand(), newXpanesCommand(), newCloseWorkspaceCommand(), newCloseWindowCommand(), newClearHistoryCommand(), newTimeMarksCommand(), newRecordPaneCommand(), newPipePaneCommand())
	rootCmd.AddCommand(newAgentHookCommand(), newAgentStatusLineCommand(), newIntegrationCommand(), newDoctorCommand(), newMCPCommand())
	rootCmd.AddCommand(newTmuxCommand(), newTmuxShimCommand(), newTmuxPaneCommand())
	rootCmd.AddCommand(newAgentProtoCommand(), newAgentLogCommand(), newReadAgentCommand(), newTellAgentCommand(), newStopTurnCommand(), newNotifyCommand(), newStatusCommand(), newPairCommand())
	rootCmd.AddCommand(newHerdrGroupCommand("pane"), newHerdrGroupCommand("notification"))
	rootCmd.AddCommand(newPluginsCommand(), newPluginCellCommand(), newPluginNotifyCommand())
	rootCmd.AddCommand(newCpCommand(), newTransfersCommand())
	rootCmd.AddCommand(newServerCommand(), newConnectCommand(), newRelayCommand())
	rootCmd.AddCommand(newMermaidCommand())
	rootCmd.AddCommand(newTMLCommand())
	rootCmd.AddCommand(newKitCommand())

	rootCmd.AddGroup(&cobra.Group{ID: groupGettingStarted, Title: "getting started"})
	rootCmd.AddCommand(newTutorCommand())
	rootCmd.AddCommand(newTourCommand())
	rootCmd.AddCommand(newThanksCommand())
	rootCmd.AddCommand(newNoticeCommand())
	rootCmd.AddCommand(newEnvCommand())

	addExplorers(rootCmd)
	rejectUnknownSubcommands(rootCmd)
	refuseUnreadArgs(rootCmd)
	return rootCmd
}

func rejectUnknownSubcommands(cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		rejectUnknownSubcommands(sub)
	}
	if !cmd.HasParent() || !cmd.HasSubCommands() || cmd.Run != nil || cmd.RunE != nil {
		return
	}
	cmd.Args = func(c *cobra.Command, args []string) error {
		if len(args) == 1 && args[0] == "help" {
			return nil
		}
		return cobra.NoArgs(c, args)
	}
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		return c.Help()
	}
}

func registerInterfaceFlags(cmds ...*cobra.Command) {
	for _, cmd := range cmds {
		interfaceFlags.Register(cmd.Flags())
	}
}

func findLayoutTemplate(name string) (app.LayoutTemplate, error) {
	templates, err := app.LoadLayoutTemplates()
	if err != nil {
		return app.LayoutTemplate{}, err
	}
	for _, t := range templates {
		if t.Name == name {
			return t, nil
		}
	}
	return app.LayoutTemplate{}, errfmt.Errorf("no layout named %q. Run 'tuios layout list' to see the saved layouts", name)
}

func newAttachCommand() *cobra.Command {
	var createIfMissing bool
	var attachHost string
	var attachHold bool
	var attachSSH bool

	attachCmd := &cobra.Command{
		Use:     "attach [session-name]",
		Args:    cobra.MaximumNArgs(1),
		Short:   "Attach to a tuios session",
		Aliases: []string{"a"},
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			host := attachHost
			create := createIfMissing
			hold := attachHold
			sshFlag := attachSSH
			return scheduleLongRun(func() error {
				if host != "" {
					return runAttachOnHost(host, name, create, hold, sshFlag)
				}
				return holdAfter(runAttach(name, create), hold)
			})
		},
	}
	attachCmd.Flags().BoolVarP(&createIfMissing, "create", "c", false, "Create session if it doesn't exist")
	attachCmd.Flags().StringVar(&attachHost, "host", "", "Attach to a session on this host from the [hosts] table")
	attachCmd.Flags().BoolVar(&attachSSH, "ssh", false, "With --host, run ssh to the host and its own tuios instead of attaching here")
	attachCmd.Flags().BoolVar(&attachHold, "hold", false, "After a failure, wait for enter before the command exits")
	attachCmd.Flags().BoolVar(&attachForce, "force", false, "Attach even from a pane of the same session")
	attachCmd.Flags().BoolVarP(&attachDetachOthers, "detach-others", "d", false, "Detach every other client of the session, as tmux attach -d does")
	attachCmd.Flags().BoolVar(&attachTerminalMode, "terminal-mode", false, "Start in terminal mode, whatever startup.start_in_terminal_mode says")
	attachCommand = attachCmd
	attachCmd.Flags().BoolVar(&attachAfterRestart, "after-restart", false, "Say that the daemon restarted when the client starts")
	_ = attachCmd.Flags().MarkHidden("after-restart")
	attachCmd.Flags().StringVar(&attachAfterUpgrade, "after-upgrade", "", "Say that this client follows a live upgrade to this version")
	_ = attachCmd.Flags().MarkHidden("after-upgrade")
	attachCmd.Flags().BoolVar(&attachAfterCatchUp, "after-catch-up", false, "Say that this client restarted on the version the daemon runs")
	_ = attachCmd.Flags().MarkHidden("after-catch-up")
	registerHostNameCompletion(attachCmd, "host")
	return attachCmd
}

func newNewCommand() *cobra.Command {
	var newDetach bool
	var newHost string
	var newHold bool
	var newGlobal bool
	var newSSH bool
	var newCwd string
	var newSpace string
	newCmd := &cobra.Command{
		Use:     "new [session-name]",
		Args:    cobra.MaximumNArgs(1),
		Short:   "Create a new tuios session",
		Aliases: []string{"n"},
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) > 0 {
				name = args[0]
			}
			host := newHost
			detach := newDetach
			hold := newHold
			global := newGlobal
			sshFlag := newSSH
			cwd := newCwd
			space := newSpace
			return scheduleLongRun(func() error {
				if host != "" {
					if cwd != "" {
						return errfmt.Errorf("--cwd is a directory on this machine, so it cannot be used with --host")
					}
					if space != "" {
						return errfmt.Errorf("--space cannot be used with --host. Run 'tuios set-session-space' on the host after you create the session")
					}
					return runNewOnHost(host, name, detach, hold, sshFlag)
				}
				dir, err := newSessionStartDir(cwd)
				if err != nil {
					return err
				}
				newSessionDir = dir
				if space != "" {
					if global {
						return errors.New(session.GlobalSpaceRefusal)
					}
					return runNewSessionInSpace(name, space, detach)
				}
				if global {
					return runNewGlobalSessionDetached(name)
				}
				if detach {
					return runNewSessionDetached(name)
				}
				return runNewSession(name)
			})
		},
	}
	newCmd.Flags().BoolVarP(&newDetach, "detach", "d", false, "Create the session headless without attaching a client")
	newCmd.Flags().StringVar(&newHost, "host", "", "Create the session on this host from the [hosts] table")
	newCmd.Flags().BoolVar(&newSSH, "ssh", false, "With --host, run ssh to the host and its own tuios instead of attaching here")
	newCmd.Flags().BoolVar(&newGlobal, "global", false, "Create a global session, which holds panes from more than one machine")
	newCmd.Flags().BoolVar(&newHold, "hold", false, "After a failure, wait for enter before the command exits")
	newCmd.Flags().StringVar(&newCwd, "cwd", "", "Directory the session's windows start in (default: the current directory)")
	newCmd.Flags().StringVar(&newSpace, "space", "", "File the session under this space, a named group of related sessions")
	registerHostNameCompletion(newCmd, "host")
	return newCmd
}

func newDaemonCommand() *cobra.Command {
	var daemonLogLevel string
	var daemonNoRestore bool
	var daemonAdoptFD int
	var daemonService bool
	daemonCmd := &cobra.Command{
		Use:   "daemon",
		Short: "Run the tuios daemon in the foreground",
		RunE: func(_ *cobra.Command, _ []string) error {
			logLevel := daemonLogLevel
			noRestore := daemonNoRestore
			adoptFD := daemonAdoptFD
			service := daemonService
			return scheduleLongRun(func() error {
				if logLevel != "" {
					session.SetDebugLevel(session.ParseDebugLevel(logLevel))
				}
				startPprofServer()
				if err := startCPUProfile(); err != nil {
					return err
				}
				defer stopCPUProfile()
				if adoptFD > 0 {
					if service {
						loginenv.Start(os.Getenv("SHELL"))
					}
					return runAdoptingDaemon(adoptFD)
				}
				if service {
					return runServiceDaemon(noRestore)
				}
				return runDaemon(true, noRestore)
			})
		},
	}
	daemonCmd.Flags().StringVar(&daemonLogLevel, "log-level", "", "Debug log level: off, errors, basic, messages, verbose, trace")
	daemonCmd.Flags().BoolVar(&daemonNoRestore, "no-restore", false, "Do not auto-restore saved sessions on start (use 'tuios resurrect' to restore on demand)")
	daemonCmd.Flags().IntVar(&daemonAdoptFD, adoptFDFlag, 0, "Adopt the panes a live upgrade handed over on this descriptor")
	_ = daemonCmd.Flags().MarkHidden(adoptFDFlag)
	daemonCmd.Flags().BoolVar(&daemonService, "service", false, "A service manager started this daemon")
	_ = daemonCmd.Flags().MarkHidden("service")
	daemonCmd.AddCommand(handoffAcceptsCommand(), handoffKeeperCommand(), daemonUpgradeCommand(),
		newDaemonInstallServiceCommand(), newDaemonUninstallServiceCommand(), newDaemonServiceStatusCommand())
	return daemonCmd
}

func newSendKeysCommand() *cobra.Command {
	var sendKeysSession string
	var sendKeysLiteral bool
	var sendKeysRaw bool
	var sendKeysWindow string
	var sendKeysRepeat int
	var sendKeysJSON bool
	var sendKeysAllowBlocked bool
	sendKeysCmd := &cobra.Command{
		Use:   "send-keys <keys>",
		Short: "Send keys (arrows, page keys, ctrl+c) to a pane",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runSendKeys(sendKeysSession, args[0], sendKeysLiteral, sendKeysRaw, sendKeysWindow, sendKeysRepeat, sendKeysAllowBlocked, sendKeysJSON)
		},
	}
	addSessionFlag(sendKeysCmd, &sendKeysSession)
	sendKeysCmd.Flags().BoolVarP(&sendKeysLiteral, "literal", "l", false, "Write the argument to the window's terminal unchanged, with no key names")
	sendKeysCmd.Flags().BoolVarP(&sendKeysRaw, "raw", "r", false, "Treat each character as a separate key (no splitting on space/comma)")
	addWindowFlag(sendKeysCmd, &sendKeysWindow, "Target window: id, index, name or id prefix (default: the attached client, else the focused window)")
	sendKeysCmd.Flags().IntVarP(&sendKeysRepeat, "repeat", "N", 1, "Send the whole sequence this many times (1 to 1000)")
	addJSONFlag(sendKeysCmd, &sendKeysJSON)
	sendKeysCmd.Flags().BoolVar(&sendKeysAllowBlocked, "allow-blocked", false, "From a pane, send keys into a pane that waits on a prompt. Read the prompt first")

	sendKeysCmd.ValidArgsFunction = func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return getSendKeysCompletions(toComplete), cobra.ShellCompDirectiveNoFileComp
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return sendKeysCmd
}
