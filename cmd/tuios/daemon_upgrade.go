package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/hostsync"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

func killServerCommand() string { return serverCommand("kill-server") }

func serverCommand(sub string) string {
	if name := serverscope.Name(); name != "" {
		return "tuios --server " + name + " " + sub
	}
	return "tuios " + sub
}

const adoptFDFlag = "adopt-fd"

func handoffArgs(manifestFD int) []string {
	args := make([]string, 0, len(os.Args))
	skipValue := false
	for _, a := range os.Args[1:] {
		if skipValue {
			skipValue = false
			continue
		}
		if a == "--cpuprofile" {
			skipValue = true
			continue
		}
		if strings.HasPrefix(a, "--cpuprofile=") {
			continue
		}
		if strings.HasPrefix(a, "--"+adoptFDFlag) {
			continue
		}
		args = append(args, a)
	}
	return append(args, "--"+adoptFDFlag+"="+strconv.Itoa(manifestFD))
}

func runAdoptingDaemon(manifestFD int) error {
	err := session.NewDaemon(foregroundDaemonConfig()).RunAdopted(manifestFD)
	session.RemoveTempFolders()
	return err
}

func handoffAcceptsCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "handoff-accepts",
		Short:  "Print the live upgrade versions this binary accepts",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data, err := jsonx.Marshal(session.LocalHandoffAccepts(version))
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return err
		},
	}
}

func handoffKeeperCommand() *cobra.Command {
	var hold string
	cmd := &cobra.Command{
		Use:    "handoff-keeper --hold FD,... -- BINARY ARGS...",
		Short:  "Hold a live upgrade's descriptors until the new daemon image is up",
		Hidden: true,
		Args:   cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fds, err := session.ParseKeeperHold(hold)
			if err != nil {
				return err
			}
			return session.RunHandoffKeeper(fds, args)
		},
	}
	cmd.Flags().StringVar(&hold, "hold", "", "The descriptor numbers the manifest names, in the order this process holds them from descriptor 4")
	return cmd
}

func daemonUpgradeCommand() *cobra.Command {
	var binary string
	var asJSON, orRestart, check bool
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade the running daemon to a new binary without ending any pane's program",
		Long: `Upgrade the running daemon to a new tuios binary in place.

Every pane's program keeps running, with the same process, the same terminal
and the same screen, and the daemon keeps its pid. Attached clients are told
the daemon is being upgraded and exit; attach again to continue.

The new binary is run once first and must say it can take this daemon's
state. A refusal changes nothing. If the new binary starts and cannot take
the panes over, the daemon goes back to the binary it was running, with every
pane, and the command says so.

Run from inside a pane, the upgrade waits for you to confirm it: every
attached client shows a dialog with the binary's full path, its version and
the pane that asked. Only a key you press at a client answers it, and No is
the default. No, Esc, a minute without an answer, or no attached client
refuses it. A plugin is always refused.

--or-restart is for an installer or a script that wants the daemon on the new
binary in any case. When the daemon cannot be upgraded live, because it
predates live upgrades, it holds what cannot be handed over (a pane on
another machine, a running fan check), or the binary cannot take its state,
the command says why and restarts the daemon with the binary instead, which
ends running programs. With no daemon running, it starts one. A daemon that
went back to its old binary is not restarted: its programs are still
running, and the command fails so the reason can be read in 'tuios logs'.
Nor is a daemon that refused because the command runs in one of its panes
and no Yes came in the dialog: a restart would end that pane.

Live upgrades are experimental, macOS and Linux only, and need a daemon from
a build that has them. 'tuios restart-server' moves any daemon to the newest
tuios installed, and stops every program in every pane. Use --server NAME to
upgrade a named daemon.`,
		Example: `  tuios daemon upgrade
  tuios daemon upgrade --binary ~/bin/tuios-next
  tuios --server test daemon upgrade --binary ./tuios
  tuios daemon upgrade --binary ~/.local/bin/tuios --or-restart
  tuios daemon upgrade --check`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if check {
				return runDaemonUpgradeCheck(cmd.OutOrStdout(), binary, asJSON)
			}
			return runDaemonUpgrade(cmd.OutOrStdout(), binary, asJSON, orRestart)
		},
	}
	cmd.Flags().StringVar(&binary, "binary", "", "The tuios binary to run the daemon as. Defaults to this tuios")
	addJSONFlag(cmd, &asJSON, "Print the outcome as one JSON object")
	cmd.Flags().BoolVar(&check, "check", false, "Say what the upgrade would do, and change nothing")
	cmd.Flags().BoolVar(&orRestart, "or-restart", false, "When the daemon cannot be upgraded live, restart it with the binary instead, which ends running programs. Start one when none runs")
	return cmd
}

const daemonUpgradeWait = 60 * time.Second

const (
	upgradeActionUpgraded  = "upgraded"
	upgradeActionRestarted = "restarted"
	upgradeActionStarted   = "started"
	upgradeActionFallback  = "fallback"
	upgradeActionRefused   = "refused"
	upgradeActionFailed    = "failed"
)

type upgradeOutcome struct {
	Action       string                `json:"action"`
	PID          int                   `json:"pid"`
	From         string                `json:"from"`
	To           string                `json:"to"`
	Binary       string                `json:"binary"`
	Panes        int                   `json:"panes"`
	Clients      int                   `json:"clients"`
	Seconds      float64               `json:"seconds"`
	ClosedRemote []string              `json:"closed_remote,omitempty"`
	Fallback     bool                  `json:"fallback"`
	Recovered    bool                  `json:"recovered"`
	Instance     string                `json:"instance"`
	Handoff      *session.HandoffStats `json:"handoff,omitempty"`
	Reason       string                `json:"reason,omitempty"`
	Unconfirmed  bool                  `json:"unconfirmed,omitempty"`
	Code         string                `json:"code,omitempty"`
	Error        string                `json:"error,omitempty"`
}

type notLiveError struct {
	reason      string
	running     bool
	from        string
	unconfirmed bool
	code        string
	err         error
}

func (e *notLiveError) Error() string { return e.err.Error() }

func unconfirmedCode(code string) bool {
	return code == session.ErrVerbForbidden || code == session.ErrVerbUpgradeNotAnswered
}

func upgradeRefusalError(verr *session.VerbCallError) *diagnosticError {
	what := strings.TrimSuffix(verr.Message, ".") + "."
	switch verr.Code {
	case session.ErrVerbUpgradeNotAnswered:
		return &diagnosticError{What: what,
			Cause: "nobody answered the dialog at an attached client in time.",
			Fix:   "nothing was changed. Run 'tuios daemon upgrade' again and choose Yes in the dialog, or run it from a terminal outside tuios."}
	case session.ErrVerbForbidden:
		return &diagnosticError{What: what,
			Cause: "an upgrade asked for from a pane runs only after the person chooses Yes in the dialog.",
			Fix:   "nothing was changed. Do what the message says."}
	}
	return &diagnosticError{What: what, Cause: "the daemon refused the upgrade.", Fix: "nothing was changed. Fix what the message names and run 'tuios daemon upgrade' again."}
}
func (e *notLiveError) Unwrap() error { return e.err }

func runDaemonUpgrade(out io.Writer, binary string, asJSON, orRestart bool) error {
	say := func(format string, a ...any) {
		if !asJSON {
			fmt.Fprintf(out, format, a...)
		}
	}
	o, err := upgradeDaemon(say, binary, orRestart)
	if asJSON {
		if err != nil && o.Error == "" {
			o.Error = err.Error()
		}
		data, _ := jsonx.Marshal(o)
		fmt.Fprintln(out, string(data))
	}
	return err
}

func upgradeDaemon(say func(string, ...any), binary string, orRestart bool) (upgradeOutcome, error) {
	if binary == "" {
		exe, err := os.Executable()
		if err != nil {
			return upgradeOutcome{Action: upgradeActionFailed}, errfmt.Errorf("find this tuios: %w", err)
		}
		binary = exe
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		return upgradeOutcome{Action: upgradeActionFailed}, err
	}
	o, err := upgradeLive(say, binary)
	notLive, ok := errors.AsType[*notLiveError](err)
	if !ok {
		return o, err
	}
	if !orRestart {
		return upgradeOutcome{Action: upgradeActionRefused, Binary: binary, From: notLive.from, Reason: notLive.reason, Unconfirmed: notLive.unconfirmed, Code: notLive.code}, err
	}
	say("Not upgraded live: %s.\n", notLive.reason)
	if notLive.unconfirmed || notLive.running && os.Getenv(envvars.PaneID) != "" {
		say("The daemon was not restarted, because a restart would end the pane this command runs in. It still runs %s.\n", cmp.Or(notLive.from, "the old version"))
		return upgradeOutcome{Action: upgradeActionRefused, Binary: binary, From: notLive.from, Reason: notLive.reason, Unconfirmed: notLive.unconfirmed, Code: notLive.code}, err
	}
	return restartDaemonWith(say, binary, notLive)
}

func upgradeLive(say func(string, ...any), binary string) (upgradeOutcome, error) {
	o := upgradeOutcome{Action: upgradeActionFailed, Binary: binary}
	if err := session.CheckUpgradeBinary(binary); err != nil {
		o.Action, o.Reason = upgradeActionRefused, err.Error()
		return o, &diagnosticError{
			What:  err.Error() + ".",
			Cause: "another user could have put it there, so the daemon would refuse it too.",
			Fix:   "run this command again once the file is fixed. Nothing was changed.",
		}
	}
	if runtime.GOOS == "windows" {
		running, err := session.DaemonAvailable()
		if err != nil {
			return o, err
		}
		return o, &notLiveError{reason: "live upgrades are not supported on Windows", running: running, err: session.ErrHandoffUnsupported}
	}

	client, err := dialVerb()
	if err != nil {
		if mismatch, ok := errors.AsType[*session.ProtocolMismatchError](err); ok {
			return o, &notLiveError{
				reason:  fmt.Sprintf("the daemon (%s, pid %d) speaks a control protocol this tuios does not", cmp.Or(mismatch.DaemonVersion, "unknown version"), mismatch.DaemonPID),
				running: true, from: mismatch.DaemonVersion, err: err,
			}
		}
		if errors.Is(err, daemonsock.ErrBusy) {
			return o, &notLiveError{reason: "the daemon is busy", running: true, err: err}
		}
		if running, probeErr := session.DaemonAvailable(); probeErr != nil {
			return o, probeErr
		} else if !running {
			return o, &notLiveError{reason: "no daemon is running", err: err}
		}
		return o, err
	}
	raw, err := client.Call("hello", map[string]any{"client": "tuios", "version": version, "protocol": session.VerbProtocolVersion})
	if err != nil {
		_ = client.Close()
		return o, err
	}
	var before struct {
		PID      int    `json:"pid"`
		Instance string `json:"instance"`
		Version  string `json:"daemon_version"`
		Handoff  int    `json:"handoff"`
	}
	_ = jsonx.Unmarshal(raw, &before)
	o.From = before.Version

	acc, err := handoffAcceptsOf(binary, before.Handoff)
	if err != nil {
		_ = client.Close()
		return o, &notLiveError{
			reason: fmt.Sprintf("%s cannot take the daemon over: %v", binary, err), running: true, from: before.Version,
			err: &diagnosticError{
				What:  fmt.Sprintf("%s cannot take the daemon over: %v.", binary, err),
				Cause: "it is not a tuios, or a tuios from before live upgrades.",
				Fix:   "pass a tuios with --binary. To run another tuios, use '" + serverCommand("restart-server") + "'. It stops every program in every pane, and lists them before it asks.",
			},
		}
	}
	if os.Getenv(envvars.PaneID) != "" {
		say("Asking you to confirm the upgrade in the tuios dialog...\n")
	}
	if before.Handoff > 0 {
		say("Checking %s (%s) accepts this daemon's state (handoff v%d)... ", binary, acc.Version, before.Handoff)
	} else {
		say("Checking %s (%s) accepts this daemon's state... ", binary, acc.Version)
	}

	started := time.Now()
	raw, err = client.CallWithTimeout("daemon-upgrade", map[string]any{"binary": binary}, session.UpgradeConfirmWait+daemonUpgradeWait)
	_ = client.Close()
	if err != nil {
		var verr *session.VerbCallError
		if errors.As(err, &verr) && unconfirmedCode(verr.Code) {
			say("not confirmed\n")
		} else {
			say("refused\n")
		}
		if errors.As(err, &verr) && verr.Code == session.ErrVerbUnknownVerb {
			return o, &notLiveError{
				reason: fmt.Sprintf("the daemon (%s, pid %d) predates live upgrades", before.Version, before.PID), running: true, from: before.Version,
				err: &diagnosticError{
					What:  fmt.Sprintf("The daemon (%s, pid %d) predates live upgrades.", before.Version, before.PID),
					Cause: "it is from a build that cannot hand its panes over.",
					Fix:   "run '" + serverCommand("restart-server") + "', which stops every program in every pane, and lists them before it asks. The next upgrade can be live.",
				},
			}
		}
		if errors.As(err, &verr) {
			return o, &notLiveError{
				reason: "the daemon refused: " + verr.Message, running: true, from: before.Version,
				unconfirmed: unconfirmedCode(verr.Code), code: verr.Code,
				err: upgradeRefusalError(verr),
			}
		}
		return o, err
	}
	var accepted struct {
		Panes         int      `json:"panes"`
		ManifestBytes int64    `json:"manifest_bytes"`
		Clients       int      `json:"clients"`
		To            string   `json:"to"`
		From          string   `json:"from"`
		ClosedRemote  []string `json:"closed_remote"`
	}
	_ = jsonx.Unmarshal(raw, &accepted)
	say("ok\n")
	if n := len(accepted.ClosedRemote); n > 0 {
		say("Closed %d exited %s on other machines, which cannot be handed over: %s.\n",
			n, plural.Word(n, "pane", "panes"), strings.Join(accepted.ClosedRemote, "; "))
	}
	say("Paused %d %s, saved their screens (%s).\n", accepted.Panes, plural.Word(accepted.Panes, "pane", "panes"), units.Bytes(accepted.ManifestBytes))
	say("Starting %s in place (pid %d kept)...\n", accepted.To, before.PID)

	after, err := awaitUpgradedDaemon(before.Instance, daemonUpgradeWait)
	if err != nil {
		return o, err
	}
	o = upgradeOutcome{
		Action: upgradeActionUpgraded,
		PID:    after.PID, From: accepted.From, To: after.Version, Binary: binary,
		Panes: accepted.Panes, Clients: accepted.Clients, Seconds: time.Since(started).Seconds(),
		ClosedRemote: accepted.ClosedRemote,
		Instance:     after.Instance, Handoff: after.Upgrade,
	}
	if after.Upgrade != nil {
		o.Fallback, o.Recovered = after.Upgrade.Fallback, after.Upgrade.Recovered
	}
	if o.Recovered {
		o.Action = upgradeActionFallback
		return o, &diagnosticError{
			What:  fmt.Sprintf("%s died before it was up, so the daemon was started again from %s, as pid %d (was %d).", binary, o.To, after.PID, before.PID),
			Cause: "the new binary crashed or was killed while it took the panes over. The keeper the upgrade left holding them brought the previous binary back. The daemon log says what it saw.",
			Fix:   "every program is still running, with the same pid. The daemon is no longer their parent: on Linux before 6.15 the exit status of a program that ends from now on is not known. Run 'tuios logs' to see what failed.",
		}
	}
	if o.Fallback {
		o.Action = upgradeActionFallback
		return o, &diagnosticError{
			What:  fmt.Sprintf("%s started and could not take the panes over, so the daemon went back to %s.", binary, o.To),
			Cause: "the new binary failed while it adopted the panes. The daemon log says why.",
			Fix:   "every program is still running. Run 'tuios logs' to see what failed.",
		}
	}
	if after.PID != before.PID {
		o.Action = upgradeActionFailed
		return o, errfmt.Errorf("the daemon's pid changed from %d to %d: it was restarted, not upgraded", before.PID, after.PID)
	}
	say("Upgraded in %.2f s. %d %s and their programs kept.", o.Seconds, o.Panes, plural.Word(o.Panes, "pane", "panes"))
	if n := len(o.ClosedRemote); n > 0 {
		say(" %d exited %s on other machines closed.", n, plural.Word(n, "pane", "panes"))
	}
	if o.Clients > 0 {
		say(" %d attached %s dropped. tuios clients on this machine reattach by themselves.", o.Clients, plural.Word(o.Clients, "client was", "clients were"))
	}
	say("\n")
	return o, nil
}

const restartBudget = 60 * time.Second

func restartDaemonWith(say func(string, ...any), binary string, why *notLiveError) (upgradeOutcome, error) {
	o := upgradeOutcome{Action: upgradeActionFailed, Binary: binary, From: why.from, Reason: why.reason}
	notRun := func(err error) error {
		return &diagnosticError{
			What:  fmt.Sprintf("%s was not run, so the daemon was neither upgraded nor restarted.", binary),
			Cause: plainLine(err.Error()),
			Fix:   "pass a tuios with --binary. Nothing was changed.",
		}
	}
	pin, err := session.PinUpgradeBinary(binary)
	if err != nil {
		return o, notRun(err)
	}
	to, err := runBinary(binary, "--version")
	if err != nil {
		return o, &diagnosticError{
			What:  fmt.Sprintf("%s does not run, so the daemon was neither upgraded nor restarted.", binary),
			Cause: plainLine(err.Error()),
			Fix:   "pass a tuios with --binary. Nothing was changed.",
		}
	}
	o.To, _ = hostsync.ParseVersionLine(firstLine(to))
	var old upgradedDaemon
	if why.running {
		if err := pin.Unchanged(); err != nil {
			return o, notRun(err)
		}
		if !errors.Is(why.err, daemonsock.ErrBusy) {
			old, _ = reachDaemon()
		}
		say("Restarting the daemon with %s (%s), which ends the programs in its panes...\n", binary, cmp.Or(o.To, "unknown version"))
		if out, err := runBinary(binary, "kill-server"); err != nil {
			return o, &diagnosticError{
				What:  "The daemon did not stop, so it still runs the old build.",
				Cause: plainLine(hostsync.LastLine(out)),
				Fix:   "run '" + killServerCommand() + "' to see why.",
			}
		}
	} else {
		say("Starting the daemon with %s (%s)...\n", binary, cmp.Or(o.To, "unknown version"))
	}
	stopped := "The daemon did not start."
	if why.running {
		stopped = "The old daemon stopped and the new one did not start."
	}
	if err := pin.Unchanged(); err != nil {
		return o, &diagnosticError{
			What:  stopped,
			Cause: plainLine(err.Error()) + ", so it was not run.",
			Fix:   "check the file, then run '" + binary + " start-server'. The sessions come back when a daemon starts.",
		}
	}
	if out, err := runBinary(binary, "start-server"); err != nil {
		return o, &diagnosticError{
			What:  stopped,
			Cause: plainLine(hostsync.LastLine(out)),
			Fix:   "run '" + binary + " start-server' to see why. The sessions come back when it starts.",
		}
	}
	h, err := reachDaemon()
	if err != nil {
		return o, &diagnosticError{
			What:  "start-server returned, and no daemon answers.",
			Cause: plainLine(err.Error()),
			Fix:   "run 'tuios logs' to see why, then '" + binary + " start-server'. The sessions come back when a daemon starts.",
		}
	}
	if why.running && (old.PID != 0 && h.PID == old.PID || old.Instance != "" && h.Instance == old.Instance) {
		return o, &diagnosticError{
			What:  fmt.Sprintf("The daemon that answers after the restart is the old one (pid %d), so it still runs the old build.", h.PID),
			Cause: "kill-server returned without stopping it.",
			Fix:   "run '" + killServerCommand() + "' to see why.",
		}
	}
	o.PID, o.Instance, o.To = h.PID, h.Instance, cmp.Or(h.Version, o.To)
	o.Action = upgradeActionRestarted
	if !why.running {
		o.Action = upgradeActionStarted
	}
	if why.running {
		say("Restarted. The daemon runs %s (pid %d). Its sessions come back with their layout and new shells.\n", cmp.Or(o.To, "unknown version"), o.PID)
	} else {
		say("Started. The daemon runs %s (pid %d).\n", cmp.Or(o.To, "unknown version"), o.PID)
	}
	return o, nil
}

func reachDaemon() (upgradedDaemon, error) {
	client, err := dialVerb()
	if err != nil {
		if m, ok := errors.AsType[*session.ProtocolMismatchError](err); ok && m.DaemonPID > 0 {
			return upgradedDaemon{PID: m.DaemonPID, Version: m.DaemonVersion}, nil
		}
		return upgradedDaemon{}, err
	}
	defer func() { _ = client.Close() }()
	raw, err := client.Call("hello", map[string]any{"client": "tuios", "version": version, "protocol": session.VerbProtocolVersion})
	if err != nil {
		return upgradedDaemon{}, err
	}
	var h upgradedDaemon
	return h, jsonx.Unmarshal(raw, &h)
}

func runBinary(binary string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), restartBudget)
	defer cancel()
	//tuios:allow-exec the tuios a restart moves the daemon onto, run as its own kill-server and start-server
	cmd := exec.CommandContext(ctx, binary, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

type upgradedDaemon struct {
	PID      int                   `json:"pid"`
	Instance string                `json:"instance"`
	Version  string                `json:"daemon_version"`
	Upgrade  *session.HandoffStats `json:"upgrade"`
}

func awaitUpgradedDaemon(old string, wait time.Duration) (upgradedDaemon, error) {
	deadline := time.Now().Add(wait)
	var last error
	for time.Now().Before(deadline) {
		step := time.Now().Add(min(50*time.Millisecond, time.Until(deadline)))
		client, err := session.DialVerbClientUntil(version, step)
		if err == nil {
			var raw json.RawMessage
			raw, err = client.CallWithTimeout("hello", map[string]any{"client": "tuios", "version": version, "protocol": session.VerbProtocolVersion}, time.Until(step))
			_ = client.Close()
			if err == nil {
				var h upgradedDaemon
				if err = jsonx.Unmarshal(raw, &h); err == nil {
					if h.Instance != old {
						return h, nil
					}
					return h, &diagnosticError{
						What:  "The daemon could not exec the new binary and carried on as it was.",
						Cause: "the exec failed after the clients were dropped. The daemon log says why.",
						Fix:   "every program is still running. Attach again, and run 'tuios logs' to see what failed.",
					}
				}
			}
		}
		last = err
		time.Sleep(time.Until(step))
	}
	return upgradedDaemon{}, &diagnosticError{
		What:  fmt.Sprintf("The daemon did not answer within %s of the upgrade: %v.", wait, last),
		Cause: "the new image is still adopting the panes, or it and the fallback both failed.",
		Fix:   "run 'tuios ls' to check. If the daemon is gone, 'tuios start-server' restores the sessions, and the programs in them have ended.",
	}
}

func handoffAcceptsOf(binary string, writes int) (session.HandoffAccepts, error) {
	var acc session.HandoffAccepts
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var stdout bytes.Buffer
	//tuios:allow-exec the binary a live upgrade is about to exec, run once to ask what it takes
	cmd := exec.CommandContext(ctx, binary, "daemon", "handoff-accepts")
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return acc, errfmt.Errorf("it did not answer handoff-accepts (%w)", err)
	}
	if err := jsonx.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &acc); err != nil {
		return acc, errors.New("it answered handoff-accepts with something that is not its answer")
	}
	if writes > 0 && (writes < acc.Handoff[0] || writes > acc.Handoff[1]) {
		return acc, errfmt.Errorf("it reads handoff v%d to v%d, and this daemon writes v%d", acc.Handoff[0], acc.Handoff[1], writes)
	}
	return acc, nil
}
