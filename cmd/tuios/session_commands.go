package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/debuglog"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/handover"
	"github.com/Gaurav-Gosain/tuios/internal/hooks"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/localclient"
	"github.com/Gaurav-Gosain/tuios/internal/memtrim"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

var attachTerminalMode bool

var attachFocusWindow string

func runAttach(sessionName string, createIfMissing bool) error {
	if !nestedAllowed() {
		if err := session.CheckNestedAttach(sessionName); err != nil {
			nested, _ := session.AsNestedAttach(err)
			return explainNestedAttach(nested, nil)
		}
	}

	if err := checkTerminal(); err != nil {
		return err
	}

	if sessionName != "" && !createIfMissing {
		if err := ensureAttachTargetOrStart(sessionName); err != nil {
			return err
		}
	} else {
		if running, err := session.DaemonAvailable(); err != nil {
			return err
		} else if !running {
			saved := session.ReportBeforeStart(os.Stdout, sessionName)
			if err := ensureDaemonWithNotice(saved > 0 || sessionName != ""); err != nil {
				return err
			}
		}
	}

	if attachFocusWindow != "" && sessionName != "" {
		focusBeforeAttach(sessionName, attachFocusWindow)
	}

	return runDaemonSession(sessionName, createIfMissing)
}

func focusBeforeAttach(sessionName, window string) {
	client, err := dialVerb()
	if err != nil {
		return
	}
	defer func() { _ = client.Close() }()
	if _, err := client.Call("focus-window", map[string]any{
		"session": sessionName,
		"window":  window,
	}); err != nil {
		log.Printf("startup.window: cannot focus %q in session %q: %v", window, sessionName, err)
	}
}

var attachNotices []string

func ensureAttachTargetOrStart(sessionName string) error {
	if err := session.CheckSocketEnv(); err != nil {
		return err
	}
	client, err := dialVerb()
	if err == nil {
		defer func() { _ = client.Close() }()
		return ensureAttachTargetWith(client, sessionName)
	}
	if !daemonsock.Absent(err) {
		if _, availErr := session.DaemonAvailable(); availErr != nil {
			return availErr
		}
		return err
	}
	session.ReportBeforeStart(os.Stdout, sessionName)
	if err := ensureDaemon(); err != nil {
		return err
	}
	return ensureAttachTarget(sessionName, false)
}

func ensureAttachTarget(sessionName string, createIfMissing bool) error {
	if sessionName == "" || createIfMissing {
		return nil
	}

	client, err := dialVerb()
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	return ensureAttachTargetWith(client, sessionName)
}

func ensureAttachTargetWith(client *session.VerbClient, sessionName string) error {
	sessions, err := listSessionInfos(client)
	if err != nil {
		return nil
	}

	names := make([]string, 0, len(sessions))
	for _, s := range sessions {
		names = append(names, s.Name)
		if s.Name != sessionName {
			continue
		}
		if s.Attached {
			_, policy := attachSessionInfo(client, sessionName)
			attachNotices = append(attachNotices, sharedSessionNotice(sessionName, policy))
		}
		if s.Restored {
			attachNotices = append(attachNotices, fmt.Sprintf("Session %q was %s: %s.", sessionName, session.RestoredTag, session.RestoredNote))
		}
		return nil
	}
	if len(names) > 0 {
		current, _ := attachSessionInfo(client, sessionName)
		if current != "" && current != sessionName {
			return explainRenamedSession(sessionName, current, nil)
		}
	}
	return explainMissingSession(sessionName, names)
}

func explainRenamedSession(old, current string, err error) error {
	return &diagnosticError{
		What: fmt.Sprintf("Session %q now uses the name %q.", old, current),
		Fix:  "run " + agentAttachCommand("", current),
		Err:  err,
	}
}

func attachSessionInfo(client *session.VerbClient, name string) (current, windowSize string) {
	raw, err := client.Call("session-info", map[string]any{"session": name})
	if err != nil {
		return "", ""
	}
	var res struct {
		Name       string `json:"session_name"`
		WindowSize string `json:"window_size"`
	}
	if jsonx.Unmarshal(raw, &res) != nil {
		return "", ""
	}
	return res.Name, res.WindowSize
}

func sharedSessionNotice(name, policy string) string {
	head := fmt.Sprintf("Session %q already has a client attached. tuios shares the session.", name)
	switch policy {
	case config.WindowSizeLargest:
		return head + " The session uses the size of the largest client (window_size largest). A smaller client shows part of it."
	case config.WindowSizeLatest:
		return head + " The session uses the size of the client that last had input (window_size latest). A smaller client shows part of it."
	default:
		return head + " The session uses the size of the smallest client (window_size smallest)."
	}
}

func listSessionInfos(client *session.VerbClient) ([]session.SessionInfo, error) {
	raw, err := client.Call("list-sessions", nil)
	if err != nil {
		return nil, err
	}
	var listed struct {
		Sessions []session.SessionInfo `json:"sessions"`
	}
	if err := jsonx.Unmarshal(raw, &listed); err != nil {
		return nil, err
	}
	return listed.Sessions, nil
}

var newSessionDir string

func newSessionStartDir(flag string) (string, error) {
	if flag != "" {
		return checkSessionDir(flag)
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", nil
	}
	return wd, nil
}

func prepareFirstConfig() {
	if interfaceFlags.ConfigPath != "" {
		return
	}
	path, err := config.GetConfigPath()
	if err != nil {
		return
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		loadAndApplyConfig()
	}
}

func runNewSession(sessionName string) error {
	prepareFirstConfig()
	if err := ensureDaemon(); err != nil {
		return err
	}

	if sessionName == "" {
		client := session.NewTUIClient()
		if err := client.Connect(version, 80, 24); err != nil {
			return explainDialError(err)
		}

		existingNames := client.AvailableSessionNames()
		_ = client.Close()

		sessionName = generateUniqueSessionName(existingNames)
		fmt.Printf("Creating session '%s'\n", sessionName)
	}

	return runDaemonSession(sessionName, true)
}

func runNewSessionDetached(sessionName string) error {
	return newSessionDetached(sessionName, false)
}

func runNewGlobalSessionDetached(sessionName string) error {
	return newSessionDetached(sessionName, true)
}

func newSessionDetached(sessionName string, global bool) error {
	if err := ensureDaemon(); err != nil {
		return err
	}

	client := session.NewClient(&session.ClientConfig{Version: version})
	if err := client.Connect(); err != nil {
		return explainDialError(err)
	}
	defer func() { _ = client.Close() }()

	if sessionName == "" {
		sessions, err := client.ListSessions()
		if err != nil {
			return errfmt.Errorf("failed to list sessions: %w", err)
		}
		existing := make([]string, len(sessions))
		for i, s := range sessions {
			existing[i] = s.Name
		}
		sessionName = generateUniqueSessionName(existing)
	}

	var err error
	if global {
		err = client.CreateGlobalSession(sessionName, 80, 24)
	} else {
		err = client.CreateDetachedSessionIn(sessionName, 80, 24, newSessionDir)
	}
	if err != nil {
		return err
	}

	fmt.Printf("Created detached session %q.\nTo attach, run %s\n", sessionName, agentAttachCommand("", sessionName))
	return nil
}

func generateUniqueSessionName(existingNames []string) string {
	existing := make(map[string]bool)
	for _, name := range existingNames {
		existing[name] = true
	}

	for i := 0; ; i++ {
		name := fmt.Sprintf("session-%d", i)
		if !existing[name] {
			return name
		}
	}
}

func clientLogf(format string, args ...any) {
	if debugMode || debuglog.Enabled() {
		log.Printf(format, args...)
	}
}

func runNewSessionInSpace(sessionName, space string, detach bool) error {
	if !detach {
		if err := checkTerminal(); err != nil {
			return err
		}
		prepareFirstConfig()
	}
	if err := ensureDaemon(); err != nil {
		return err
	}
	params := map[string]any{"space": space, "window": detach}
	if sessionName != "" {
		params["name"] = sessionName
	}
	if newSessionDir != "" {
		params["cwd"] = newSessionDir
	}
	raw, err := localVerb("new-session", params, 0, false)
	if err != nil {
		return err
	}
	var res struct {
		Session string `json:"session"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil || res.Session == "" {
		return errfmt.Errorf("failed to parse the new session's name: %v: %s", err, raw)
	}

	if detach {
		fmt.Printf("Created detached session %q in space %q.\nTo attach, run %s\n", res.Session, space, agentAttachCommand("", res.Session))
		return nil
	}
	return runDaemonSession(res.Session, false)
}

func runDaemonSession(sessionName string, createNew bool) error {
	return runDaemonSessionOn("", sessionName, createNew)
}

func runSessionOn(host, sessionName string, createNew bool, hostDeadline time.Time) error {
	if err := checkTerminal(); err != nil {
		return err
	}

	if runtime.GOOS != "darwin" {
		memtrim.HoldForStart()
	}
	defer app.SweepKittyTempMedia()
	var windowState json.RawMessage
	if took := handover.Taken(); took != nil {
		windowState = took.App
	}
	quiet := handover.Holding()

	local := host == "" && connectedRemote == ""
	var probe session.NestProbe
	if local && session.NestProbeSafe(os.Getenv("TERM")) {
		probe = session.WriteNestProbe(os.Stdout)
	}

	startPprofServer()
	if err := startCPUProfile(); err != nil {
		return err
	}
	defer stopCPUProfile()

	if debugMode {
		debuglog.Enable()
		if !quiet {
			fmt.Println("Debug mode enabled")
		}
	}

	userConfig, settings := loadAndApplyConfig()

	keybindRegistry := config.NewKeybindRegistry(userConfig)

	clientLogf("[CLIENT] Detecting terminal capabilities...")
	hostCaps := app.WindowStateCaps(windowState)
	if hostCaps != nil && quiet {
		app.SetClientCapabilities(hostCaps)
	} else {
		hostCaps = app.GetHostCapabilities()
	}

	clientCaps := app.ClientCapabilitiesOf(hostCaps, settings.ImageSymbols)
	clientLogf("[CLIENT] Capabilities: cell=%dx%d, kitty=%v, sixel=%v, term=%s",
		clientCaps.CellWidth, clientCaps.CellHeight, clientCaps.KittyGraphics, clientCaps.SixelGraphics, clientCaps.TerminalName)

	clientLogf("[CLIENT] Connecting to daemon...")
	client := session.NewTUIClient()
	client.AllowNested = nestedAllowed()
	client.DetachOthers = attachDetachOthers
	client.SetNestProbe(probe)
	if connectedRemote == "" {
		client.SSHAuthSock = os.Getenv("SSH_AUTH_SOCK")
	}
	client.Display = session.ClientDisplayFromEnv()
	client.UseCallerTerm()
	client.UpgradeDialog = true
	client.PluginDialog = true
	if local && createNew {
		client.StartDir = newSessionDir
	}
	if local && sessionName == "" && client.StartDir == "" {
		client.StartDir, _ = os.Getwd()
	}
	width, height := hostTerminalSize()
	if host == "" {
		client.EarlyAttach = &session.EarlyAttach{Name: sessionName, CreateNew: createNew}
	}

	var wait *hostWait
	if host == "" {
		if err := client.ConnectWithCapabilities(version, width, height, clientCaps); err != nil {
			return explainDialError(err)
		}
	} else {
		budget, out := hostAttachBudget, hostWaitOut
		if !hostDeadline.IsZero() {
			budget, out = time.Until(hostDeadline), io.Discard
			if budget <= 0 {
				return os.ErrDeadlineExceeded
			}
		}
		wait = startHostWait(host, budget, out, func() { _ = client.Close() })
		client.OnHostLinked = func() {
			wait.step(fmt.Sprintf("Connected to %s. Waiting for tuios on %s to answer...", host, host), "tuios on "+host+" to answer")
		}
		if _, err := client.ConnectThroughHost(host, version, width, height, clientCaps); err != nil {
			if wait.stop(); wait.timedOut() {
				return wait.err(err)
			}
			return explainHostConnectError(host, err)
		}
	}
	clientLogf("[CLIENT] Connected to daemon")

	if host != "" && sessionName == "" && createNew {
		sessionName = generateUniqueSessionName(client.AvailableSessionNames())
	}

	clientLogf("[CLIENT] Attaching to session '%s' (createNew=%v)", sessionName, createNew)
	if wait != nil {
		what := "the session"
		if sessionName != "" {
			what = fmt.Sprintf("session %q", sessionName)
		}
		wait.step(fmt.Sprintf("Attaching %s on %s...", what, host), "tuios on "+host+" to attach "+what)
	}
	state, err := client.AttachSession(sessionName, createNew, width, height)
	if wait != nil && !wait.stop() {
		_ = client.Close()
		return wait.err(err)
	}
	if err != nil {
		names := client.AvailableSessionNames()
		_ = client.Close()
		if nested, ok := session.AsNestedAttach(err); ok {
			return explainNestedAttach(nested, names)
		}
		if host != "" {
			return explainMissingHostSession(host, sessionName, names, err)
		}
		if current, ok := session.RenamedSessionTarget(err); ok {
			return explainRenamedSession(sessionName, current, err)
		}
		if !createNew && sessionName != "" {
			return explainMissingSession(sessionName, names)
		}
		return &diagnosticError{
			What:  fmt.Sprintf("Could not attach to session %q: %v.", sessionName, err),
			Cause: "the daemon refused the attach, usually because the session was killed between listing and attaching.",
			Fix:   "run 'tuios ls' to see live sessions, or 'tuios new' to create one.",
			Err:   err,
		}
	}
	clientLogf("[CLIENT] Attached to session, got state")
	for _, notice := range attachNotices {
		if !quiet {
			fmt.Println(notice)
		}
	}
	attachNotices = nil

	clientLogf("[CLIENT] Starting read loop")
	client.StartReadLoop()

	c := localclient.New(localclient.Stdio(), app.OSOptions{
		Client:              app.ClientLocal,
		KeybindRegistry:     keybindRegistry,
		UserConfig:          userConfig,
		ShowKeys:            interfaceFlags.ShowKeys,
		Overrides:           flagOverrides(),
		Settings:            settings,
		Width:               width,
		Height:              height,
		IsDaemonSession:     true,
		DaemonClient:        client,
		SessionName:         client.SessionName(),
		StartInTerminalMode: host == "" && attachTerminalMode,
		AfterRestart:        local && attachAfterRestart,
		AfterUpgrade:        attachAfterUpgrade,
		AfterCatchUp:        attachAfterCatchUp,
		FollowUpgrades:      connectedRemote == "",
		WindowState:         windowState,
		WindowCommand: func(e *app.UpgradeExec) (args, env []string) {
			return upgradeAttachArgs(e), clientExecEnv()
		},
		AttachedHost:    host,
		HostResumeToken: takeOuterResumeToken(),
	}, state)

	runReturned, finish := armSignalQuit(c.Program)
	handover.OnQuit(func() { c.Program.Send(tea.QuitMsg{}) })

	restoreTabs := withoutHardTabs()
	stopNotices := forwardConnectNotices(c.Program)
	finalModel, err := c.Run()
	stopNotices()
	runReturned()
	restoreTabs()
	if swap := c.OS.EndSwap(); swap != nil {
		c.OS.Cleanup()
		_ = client.Close()
		finish()
		stopCPUProfile()
		app.SweepKittyTempMedia()
		swap.Finish(clientExecEnv())
		return nil
	}
	c.Close()

	reason := app.ExitNormal
	exitSession := sessionName
	killed := false
	exitHost := host
	exitClient := client
	var restartExec *app.RestartExec
	var restartFail *app.RestartFailure
	var upgradeExec *app.UpgradeExec
	if finalOS, ok := finalModel.(*app.OS); ok {
		reason = finalOS.ExitReason
		restartExec, restartFail, upgradeExec = finalOS.RestartExec, finalOS.RestartFailure, finalOS.UpgradeExec
		if finalOS.DaemonClient != nil {
			exitClient = finalOS.DaemonClient
		}
		if name := finalOS.SessionName; name != "" {
			exitSession = name
		}
		exitHost = finalOS.AttachedHost
		killed = finalOS.QuitRequested
		if reason == app.ExitNormal && !killed {
			finalOS.SyncStateToDaemon()
		}
		c.Finish(finalOS)
	}

	_ = client.Close()

	terminal.ResetTerminal()
	finish()

	if err != nil {
		return errfmt.Errorf("program error: %w", err)
	}

	if reason == app.ExitRestarted && restartExec != nil {
		return reattachAfterRestart(restartExec)
	}
	if reason == app.ExitRestartFailed && restartFail != nil {
		return appRestartFailure(restartFail)
	}
	if reason == app.ExitUpgradeFollowed && upgradeExec != nil {
		return followUpgrade(upgradeExec)
	}

	if reason == app.ExitNestedRefused {
		return &diagnosticError{What: client.NestedRefusal()}
	}

	if reason == app.ExitDetached {
		fmt.Println(exitClient.DetachedReason())
		return reportSessionExit(exitSession, exitHost, reason, false)
	}

	if reason == app.ExitDaemonUpgraded {
		to, _ := exitClient.UpgradedTo()
		if to == "" {
			to = "a new version"
		}
		fmt.Printf("The daemon is upgrading to %s. Your programs are still running.\nTo continue, run %s\n", to, agentAttachCommand(exitHost, exitSession))
		return nil
	}

	return reportSessionExit(exitSession, exitHost, reason, killed)
}

func reportSessionExit(sessionName, host string, reason app.ExitReason, killed bool) error {
	switch reason {
	case app.ExitHostLost:
		return &diagnosticError{
			What:  fmt.Sprintf("The link to %s closed and did not come back.", host),
			Cause: "the SSH connection closed or the daemon on the host stopped.",
			Fix:   "run " + serverCommand("hosts") + " to check the link.\nTo reconnect, run " + agentAttachCommand(host, sessionName),
		}

	case app.ExitSessionKilled:
		return &diagnosticError{
			What:  fmt.Sprintf("Session %q was terminated while you were attached.", sessionName),
			Cause: "the session was killed from another client, from 'tuios kill-session', or over the control plane.",
			Fix:   "run 'tuios ls' to see remaining sessions, or 'tuios new' to start another.",
		}

	case app.ExitDaemonLost:
		return &diagnosticError{
			What:  "The connection to the tuios daemon was lost.",
			Cause: "the daemon exited, crashed, or was stopped while this client was attached.",
			Fix:   "run " + serverCommand("ls") + " to check for your session.\nIf the list shows your session, run " + agentAttachCommand(host, sessionName),
		}

	default:
		where := ""
		if host != "" {
			where = " on " + host
		}
		if killed {
			fmt.Printf("Killed session '%s'%s.\n", sessionName, where)
		} else {
			fmt.Printf("Detached from session '%s'%s.\nTo return, run %s\n", sessionName, where, agentAttachCommand(host, sessionName))
		}
		return nil
	}
}

type lsEntry struct {
	session.SessionInfo
	Saved      bool   `json:"saved,omitempty"`
	Locked     bool   `json:"locked,omitempty"`
	Server     string `json:"server,omitempty"`
	AgentTitle string `json:"agent_title,omitempty"`
}

const lsAgentTitleCells = 40

var (
	lsShowsAgentTitleOnce sync.Once
	lsShowsAgentTitleVal  bool
)

func lsShowsAgentTitle() bool {
	lsShowsAgentTitleOnce.Do(func() {

		cfg, err := config.LoadUserConfig()
		lsShowsAgentTitleVal = err != nil || cfg.Appearance.SessionAgentTitle == nil || *cfg.Appearance.SessionAgentTitle
		return
	})
	return lsShowsAgentTitleVal
}

func lsAgentTitle(s session.SessionInfo) string {
	if s.DisplayName != "" || !session.IsGeneratedSessionName(s.Name) || !lsShowsAgentTitle() {
		return ""
	}
	return session.SessionAgentTitle(s.Windows)
}

func printServerLine(socketPath string) {
	if name := serverscope.Name(); name != "" {
		fmt.Printf("Server: %s (%s)\n", name, socketPath)
	}
}

func runListClients(jsonOutput bool) error {
	raw, err := localVerb("list-clients", nil, 0, false)
	if err != nil {
		return err
	}
	var listed struct {
		Clients []session.ClientInfo `json:"clients"`
	}
	if err := jsonx.Unmarshal(raw, &listed); err != nil {
		return errfmt.Errorf("failed to parse clients: %w", err)
	}
	if jsonOutput {
		return printJSON(listed.Clients)
	}

	rows := make([][]string, 0, len(listed.Clients))
	for _, c := range listed.Clients {
		rows = append(rows, []string{c.ClientID, fmt.Sprintf("%d", c.PID), c.Session})
	}
	fmt.Println(renderTable([]string{"CLIENT ID", "PID", "SESSION"}, rows, tableColumns(2, 0, 1)))
	fmt.Printf("\n%s\n", plural.Count(len(rows), "client"))
	return nil
}

func runListSessions(jsonOutput bool) error {
	diag := session.DiagnoseDaemon()
	if !diag.Running() {
		if diag.State == session.DaemonUnreachable || diag.State == session.DaemonPermissionDenied {
			return &diagnosticError{What: diag.Explain(), Err: diag.Err}
		}
		return listSavedSessions(diag, jsonOutput)
	}

	raw, err := localVerb("list-sessions", nil, 0, false)
	if err != nil {
		return err
	}
	var listed struct {
		Sessions []session.SessionInfo `json:"sessions"`
	}
	if err := jsonx.Unmarshal(raw, &listed); err != nil {
		return errfmt.Errorf("failed to parse sessions: %w", err)
	}
	sessions := listed.Sessions

	if jsonOutput {
		entries := make([]lsEntry, 0, len(sessions))
		for _, s := range sessions {
			entries = append(entries, lsEntry{SessionInfo: s, Server: serverscope.Name(), AgentTitle: lsAgentTitle(s)})
		}
		return printJSON(entries)
	}

	if len(sessions) == 0 {
		fmt.Println("No sessions. Create one with 'tuios new', or run 'tuios resurrect' to see saved sessions.")
		printServerLine(diag.SocketPath)
		return nil
	}

	rowsBySpace := map[string][][]string{}
	anyRestored := false
	for _, s := range sessions {
		status := "detached"
		if s.Attached {
			status = "attached"
		}
		if s.Restored {
			status = session.RestoredTag
			anyRestored = true
		}

		name := s.Name
		if s.DisplayName != "" && s.DisplayName != s.Name {
			name = fmt.Sprintf("%s (%s)", s.Name, s.DisplayName)
		} else if t := lsAgentTitle(s); t != "" {
			name = fmt.Sprintf("%s (%s)", s.Name, ansi.Truncate(t, lsAgentTitleCells, "..."))
		}
		rowsBySpace[s.Space] = append(rowsBySpace[s.Space], []string{
			name,
			lsWindowsText(max(0, s.WindowCount-session.RailPanes(s.Windows)), session.ScratchPanes(s.Windows)),
			status,
			formatTimeAgo(s.Created),
			formatTimeAgo(s.LastActive),
		})
	}

	fmt.Println(renderSpaceGroups(rowsBySpace))
	fmt.Printf("\n%s\n", plural.Count(len(sessions), "session"))
	if anyRestored {
		fmt.Printf("%s: %s.\n", session.RestoredTag, session.RestoredNote)
	}
	printServerLine(diag.SocketPath)
	return nil
}

func listSavedSessions(diag session.DaemonDiagnosis, jsonOutput bool) error {
	infos, err := session.ListResurrectableInfos()
	if err != nil {
		return err
	}

	if jsonOutput {
		entries := make([]lsEntry, 0, len(infos))
		for _, info := range infos {
			entries = append(entries, lsEntry{
				SessionInfo: session.SessionInfo{
					Name:        info.Name,
					WindowCount: info.WindowCount,
					LastActive:  savedUnix(info.SavedAt),
					Space:       info.Space,
				},
				Saved:  true,
				Locked: info.Locked,
				Server: serverscope.Name(),
			})
		}
		if err := printJSON(entries); err != nil {
			return err
		}
		return &statusError{code: noDaemonStatus}
	}

	if len(infos) > 0 {
		rowsBySpace := map[string][][]string{}
		for _, info := range infos {
			rowsBySpace[info.Space] = append(rowsBySpace[info.Space], []string{
				info.Name,
				savedWindowsText(info),
				session.SavedTag,
				"-",
				formatTimeAgo(savedUnix(info.SavedAt)),
			})
		}
		fmt.Println(renderSpaceGroups(rowsBySpace))
		fmt.Printf("\n%s\n", plural.Count(len(infos), "session"))
		fmt.Printf("%s: %s.\n\n", session.SavedTag, session.SavedNote)
	}

	printServerLine(diag.SocketPath)
	fmt.Println(diag.Explain())
	return &statusError{code: noDaemonStatus}
}

func savedUnix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func printJSON(v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func renderSpaceGroups(rowsBySpace map[string][][]string) string {
	spaces := make([]string, 0, len(rowsBySpace))
	for space := range rowsBySpace {
		if space != "" {
			spaces = append(spaces, space)
		}
	}
	slices.Sort(spaces)

	width := stdoutWidth()
	heading := lipgloss.NewStyle().Bold(true)
	groups := make([]string, 0, len(rowsBySpace))
	for _, space := range spaces {
		title := renderListName(heading, space, width)
		groups = append(groups, title+"\n"+renderSessionTable(rowsBySpace[space], width))
	}
	if loose, ok := rowsBySpace[""]; ok {
		groups = append(groups, renderSessionTable(loose, width))
	}
	return strings.Join(groups, "\n\n")
}

func savedWindowsText(info session.ResurrectableInfo) string {
	if info.Locked {
		return "-"
	}
	return lsWindowsText(info.WindowCount, info.Scratch)
}

func lsWindowsText(total, scratch int) string {
	switch {
	case scratch <= 0:
		return strconv.Itoa(total)
	case scratch >= total:
		return plural.Count(scratch, "scratch pane")
	}
	return plural.Count(total-scratch, "pane") + " + " + strconv.Itoa(scratch) + " scratch"
}

func renderListName(style lipgloss.Style, name string, width int) string {
	if width <= 0 {
		return style.Render(name)
	}
	var out strings.Builder
	start, col := 0, 0
	for i := 0; i < len(name); {
		cluster, cells := ansi.FirstGraphemeCluster(name[i:], ansi.GraphemeWidth)
		if col > 0 && col+cells > width {
			out.WriteString(style.Render(name[start:i]))
			out.WriteByte('\n')
			start, col = i, 0
		}
		i += len(cluster)
		col += cells
	}
	out.WriteString(style.Render(name[start:]))
	return out.String()
}

func renderSessionTable(rows [][]string, width int) string {
	headers := []string{"NAME", "WINDOWS", "STATUS", "CREATED", "LAST ACTIVE"}
	style := tableStyle{cell: func(row, col int) lipgloss.Style {
		switch col {
		case 0:
			return tableName
		case 2:
			if rows[row][col] == "attached" {
				return tableCell.Foreground(lipgloss.Color("10"))
			}
			return tableMuted
		case 3, 4:
			return tableMuted
		default:
			return tableCell
		}
	}}
	full := renderTable(headers, rows, style)
	if width <= 0 || lipgloss.Width(full) <= width {
		return full
	}

	brief := make([][]string, len(rows))
	for i, row := range rows {
		brief[i] = row[:3]
	}
	if short := renderTable(headers[:3], brief, style); lipgloss.Width(short) <= width {
		return short
	}

	lines := make([]string, 0, 2*len(rows))
	for _, row := range rows {
		name := renderListName(tableName.Padding(0), row[0], width)
		windows := row[1]
		if n, err := strconv.Atoi(windows); err == nil {
			windows = plural.Count(n, "window")
		}
		lines = append(lines, name, ansi.Wrap("  "+row[2]+"   "+windows, width, ""))
	}
	return strings.Join(lines, "\n")
}

func formatTimeAgo(unixTime int64) string {
	if unixTime == 0 {
		return "-"
	}

	t := time.Unix(unixTime, 0)
	diff := time.Since(t)

	switch {
	case diff < time.Minute:
		return "just now"
	case diff < time.Hour:
		mins := int(diff.Minutes())
		if mins == 1 {
			return "1 min ago"
		}
		return fmt.Sprintf("%d mins ago", mins)
	case diff < 24*time.Hour:
		hours := int(diff.Hours())
		if hours == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", hours)
	case diff < 7*24*time.Hour:
		days := int(diff.Hours() / 24)
		if days == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", days)
	default:
		return t.Format("Jan 2, 2006")
	}
}

func runKillSession(sessionName string) error {
	t, err := dialSessionTarget(sessionName)
	if err != nil {
		return err
	}
	defer t.Close()

	if _, err := t.client.Call("kill-session", t.params(nil)); err != nil {
		return t.explain("kill-session", err)
	}

	fmt.Printf("Killed session '%s'%s.\n", t.session, t.on())
	return nil
}

func runResurrect(sessionName string, asJSON bool) error {
	if sessionName == "" {
		return listResurrectableSessions(asJSON)
	}
	if asJSON {
		return errors.New("--json lists the saved sessions. Run 'tuios resurrect --json' with no session name")
	}

	if err := ensureDaemon(); err != nil {
		return err
	}

	client := session.NewClient(&session.ClientConfig{Version: version})
	if err := client.Connect(); err != nil {
		return explainDialError(err)
	}
	if err := client.ResurrectSession(sessionName); err != nil {
		_ = client.Close()
		return explainResurrectFailure(sessionName, err)
	}
	_ = client.Close()

	fmt.Printf("Resurrected session '%s'\n", sessionName)

	return runDaemonSession(sessionName, false)
}

func explainResurrectFailure(sessionName string, err error) error {
	msg := err.Error()

	switch {
	case strings.Contains(msg, "was written by a newer TUIOS"):
		return &diagnosticError{
			What:  fmt.Sprintf("Session %q has saved state that this build of tuios cannot read.", sessionName),
			Cause: "the state was written by a newer tuios, so its format is not understood here.",
			Extra: []string{
				"The state file was moved out of the way so it is not retried: " + session.ResurrectionArchiveDir(),
				"Detail: " + msg,
			},
			Fix: "upgrade TUIOS to restore it, or run 'tuios new " + sessionName + "' to start fresh.",
			Err: err,
		}

	case strings.Contains(msg, "is corrupt"):
		return &diagnosticError{
			What:  fmt.Sprintf("Session %q has saved state that is corrupt and cannot be restored.", sessionName),
			Cause: "the state file was truncated or damaged, usually by an unclean shutdown or a full disk.",
			Extra: []string{
				"The damaged file was moved out of the way so it is not retried: " + session.ResurrectionArchiveDir(),
				"Detail: " + msg,
			},
			Fix: "run 'tuios new " + sessionName + "' to start a fresh session.",
			Err: err,
		}

	case strings.Contains(msg, "no resurrection data"):
		e := &diagnosticError{
			What:  fmt.Sprintf("Session %q has no saved state to restore.", sessionName),
			Cause: "the name does not match any saved session. Sessions killed with 'tuios kill-session' are removed from saved state deliberately.",
			Fix:   "run 'tuios resurrect' to list restorable sessions, or 'tuios new " + sessionName + "' to create it.",
			Err:   err,
		}
		if infos, listErr := session.ListResurrectableInfos(); listErr == nil && len(infos) > 0 {
			names := make([]string, 0, len(infos))
			for _, info := range infos {
				names = append(names, info.Name)
			}
			if closest := session.ClosestMatch(sessionName, names); closest != "" {
				e.Extra = append(e.Extra, fmt.Sprintf("Did you mean %q?", closest))
			}
			e.Extra = append(e.Extra, "Restorable: "+strings.Join(truncateList(names, 12), ", ")+".")
		}
		return e
	}

	return &diagnosticError{
		What:  fmt.Sprintf("Session %q could not be restored: %v.", sessionName, err),
		Cause: "the daemon refused the restore.",
		Fix:   "run 'tuios resurrect' to list restorable sessions.",
		Err:   err,
	}
}

func listResurrectableSessions(asJSON bool) error {
	infos, err := session.ListResurrectableInfos()
	if err != nil {
		return err
	}

	liveNames := make(map[string]bool)
	if running, err := session.DaemonAvailable(); err != nil {
		return err
	} else if running {
		client := session.NewClient(&session.ClientConfig{Version: version})
		if err := client.Connect(); err == nil {
			if sessions, err := client.ListSessions(); err == nil {
				for _, s := range sessions {
					liveNames[s.Name] = true
				}
			}
			_ = client.Close()
		}
	}

	if asJSON {
		type savedRow struct {
			Name    string `json:"name"`
			Windows int    `json:"windows"`
			Status  string `json:"status"`
			SavedAt int64  `json:"saved_at"`
			Locked  bool   `json:"locked,omitempty"`
		}
		rows := make([]savedRow, 0, len(infos))
		for _, info := range infos {
			status := "restorable"
			if liveNames[info.Name] {
				status = "live"
			}
			rows = append(rows, savedRow{Name: info.Name, Windows: info.WindowCount, Status: status, SavedAt: savedUnix(info.SavedAt), Locked: info.Locked})
		}
		return printJSON(rows)
	}

	if len(infos) == 0 {
		fmt.Println("No resurrectable sessions.")
		fmt.Printf("Saved state lives in %s. Unreadable state is moved to %s.\n",
			session.ResurrectionStateDir(), session.ResurrectionArchiveDir())
		return nil
	}

	rows := make([][]string, 0, len(infos))
	for _, info := range infos {
		status := "restorable"
		if liveNames[info.Name] {
			status = "live"
		}
		windows, saved := strconv.Itoa(info.WindowCount), "-"
		if info.Locked {
			windows = "-"
		}
		if !info.SavedAt.IsZero() {
			saved = formatTimeAgo(info.SavedAt.Unix())
		}
		rows = append(rows, []string{
			info.Name,
			windows,
			status,
			saved,
		})
	}

	t := renderTable([]string{"NAME", "WINDOWS", "STATUS", "SAVED"}, rows, tableStyle{cell: func(row, col int) lipgloss.Style {
		switch col {
		case 0:
			return tableName
		case 2:
			if rows[row][col] == "live" {
				return tableCell.Foreground(lipgloss.Color("10"))
			}
			return tableCell.Foreground(lipgloss.Color("11"))
		default:
			return tableMuted
		}
	}})

	fmt.Println(t)
	fmt.Printf("\n%s. Use 'tuios resurrect <name>' to restore.\n", plural.Count(len(infos), "resurrectable session"))
	return nil
}

func runDaemon(foreground, disableAutoRestore bool) error {
	if err := session.CheckSocketEnv(); err != nil {
		return err
	}
	if running, err := session.DaemonAvailable(); err != nil {
		return err
	} else if running {
		pid := session.GetDaemonPID()
		if pid > 0 {
			return errfmt.Errorf("a daemon is already running (PID %d). Stop it with 'tuios kill-server' first, or use it as it is", pid)
		}
		return errfmt.Errorf("a daemon is already running. Stop it with 'tuios kill-server' first, or use it as it is")
	}

	if !foreground {
		if pprofAddr != "" {
			return startDaemonBackground("--pprof", pprofAddr)
		}
		return startDaemonBackground()
	}

	if hold, err := time.ParseDuration(testknob.String("daemon_start_delay")); err == nil {
		time.Sleep(hold)
	}
	daemonCfg := foregroundDaemonConfig()
	daemonCfg.DisableAutoRestore = disableAutoRestore
	daemon := session.NewDaemon(daemonCfg)

	err := daemon.Run()
	session.RemoveTempFolders()
	return err
}

func foregroundDaemonConfig() *session.DaemonConfig {
	var daemonCfg *session.DaemonConfig
	if userConfig, err := config.LoadDaemonUserConfig(); err == nil {
		daemonCfg = session.DaemonConfigFromUser(userConfig)
	} else {
		daemonCfg = session.UnreadDaemonConfig(err)
	}
	daemonCfg.Version = version
	daemonCfg.HostDialStreams = trpclient.DialLink
	daemonCfg.HandoffArgs = func(fd int) []string {
		stopCPUProfile()
		return handoffArgs(fd)
	}
	daemonCfg.Foreground = term.IsTerminal(int(os.Stderr.Fd()))

	session.InstallDaemonLogging(daemonCfg.Foreground, daemonCfg.LogFile)

	hooks.SetVerbose(session.GetDebugLevel() >= session.DebugBasic)
	return daemonCfg
}

func runKillDaemon(restart bool) error {
	diag := session.DiagnoseDaemon()
	if diag.State == session.DaemonPermissionDenied {
		return diag.Err
	}
	if restart && diag.State == session.DaemonRunning {
		if err := session.MarkRestart(); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: the clients do not wait for the new daemon: %v\n", err)
		}
	}
	printServerLine(diag.SocketPath)

	if diag.State != session.DaemonRunning {
		if pid := session.LiveDaemonPID(diag.SocketPath); pid > 0 {
			fmt.Println("The daemon runs, but its socket does not answer.")
			return stopDaemon(pid, diag.SocketPath, func() bool { return session.ProvedDaemon(diag.SocketPath, pid) })
		}
		if errors.Is(diag.Err, daemonsock.ErrBusy) {
			return diag.Err
		}
		if session.DaemonLockHeld(diag.SocketPath) {
			return &diagnosticError{
				What:  "A process holds the start lock of the TUIOS daemon, but tuios cannot prove which one. Nothing was stopped.",
				Cause: "the daemon is starting, an older version of tuios started it, or this command runs in a sandbox that hides it.",
				Fix:   "wait a few seconds, then run 'tuios kill-server' again. If it fails again, find the daemon with 'pgrep -f \"tuios daemon\"' and stop it with 'kill <pid>'.",
			}
		}
	}

	switch diag.State {
	case session.DaemonRunning:
		pid := diag.PID
		if pid == 0 {
			pid = session.GetDaemonPID()
		}
		if pid > 0 {
			return stopDaemon(pid, diag.SocketPath, nil)
		}
		return &diagnosticError{
			What:  "The TUIOS daemon is running but its process id could not be determined.",
			Cause: "the pid file is missing, another user started the daemon, or this command runs in a sandbox that hides the daemon.",
			Fix:   "run 'tuios kill-server' outside the sandbox, as the user who started the daemon. If that fails, find the daemon with 'pgrep -f \"tuios daemon\"' and stop it with 'kill <pid>'.",
		}

	case session.DaemonStaleSocket:
		if err := os.Remove(diag.SocketPath); err != nil && !os.IsNotExist(err) {
			return &diagnosticError{
				What:  fmt.Sprintf("A stale daemon socket at %s could not be removed: %v.", diag.SocketPath, err),
				Cause: "the socket belongs to another user, or its directory is not writable.",
				Fix:   fmt.Sprintf("remove it manually with 'rm %s'.", diag.SocketPath),
				Err:   err,
			}
		}
		fmt.Printf("TUIOS daemon was not running. Removed a stale socket at %s.\n", diag.SocketPath)
		return nil

	case session.DaemonAbsent:
		fmt.Println("TUIOS daemon is not running.")
		return nil

	default:
		return &diagnosticError{
			What:  fmt.Sprintf("Could not find out if a TUIOS daemon runs: %v.", diag.Err),
			Cause: "the daemon did not answer in time, or its socket belongs to another user.",
			Fix:   "run 'tuios kill-server' again. If it fails again, find the daemon with 'pgrep -f \"tuios daemon\"' and stop it with 'kill <pid>'.",
			Err:   diag.Err,
		}
	}
}

const (
	killServerTimeout = 60 * time.Second
	killServerQuiet   = 5 * time.Second
)

const lateDaemonLook = 250 * time.Millisecond

func awaitDaemonShutdown(pid int, socketPath string, ended func() bool) error {
	deadline := time.Now().Add(killServerTimeout)
	slow := time.AfterFunc(killServerQuiet, func() {
		fmt.Printf("The daemon has not finished yet. A slow disk can cause this. tuios waits up to %d seconds.\n", int(killServerTimeout.Seconds()))
	})
	defer slow.Stop()
	err := session.WaitForDaemonShutdown(socketPath, lateDaemonLook)
	for errors.Is(err, session.ErrShutdownTimeout) && time.Now().Before(deadline) {
		if late := session.LiveDaemonPID(socketPath); late > 0 && late != pid && ended() {
			next := session.WatchProcess(late)
			if killDaemonProcess(late, func() bool { return session.ProvedDaemon(socketPath, late) }) == nil {
				pid, ended = late, next
			}
		}
		err = session.WaitForDaemonShutdown(socketPath, lateDaemonLook)
	}
	for err == nil && !ended() && session.ProvedDaemon(socketPath, pid) {
		if time.Now().After(deadline) {
			err = session.ErrShutdownTimeout
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	for exit := time.Now().Add(time.Second); err == nil && !ended() && time.Now().Before(exit); {
		time.Sleep(5 * time.Millisecond)
	}
	if err == nil {
		if unsaved := session.TakeUnsavedNote(socketPath); len(unsaved) > 0 {
			fmt.Printf("TUIOS daemon stopped. The last changes of these were not saved: %s. Check the disk. The next start uses what was saved before.\n", strings.Join(unsaved, ", "))
			return nil
		}
		fmt.Println("TUIOS daemon stopped. Session state was saved.")
		return nil
	}
	if !errors.Is(err, session.ErrShutdownTimeout) {
		return &diagnosticError{
			What:  fmt.Sprintf("Could not confirm the TUIOS daemon (PID %d) shut down: %v.", pid, err),
			Cause: "the daemon socket path could not be resolved, so there is no signal to wait on.",
			Fix:   fmt.Sprintf("check the daemon exited with 'ps -p %d', then retry.", pid),
			Err:   err,
		}
	}
	return &diagnosticError{
		What: fmt.Sprintf("The TUIOS daemon (PID %d) was asked to stop but had not finished after %s.",
			pid, killServerTimeout),
		Cause: "the disk is very slow, or the daemon does not respond.",
		Fix: fmt.Sprintf("wait and run 'tuios kill-server' again to re-check. If it stays stuck, force it with '%s' and remove %s. Force killing loses any session state that was not yet written.",
			forceKillCommand(pid), socketPath),
		Err: err,
	}
}
