package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/framecache"
	"github.com/Gaurav-Gosain/tuios/internal/hostsetup"
	"github.com/Gaurav-Gosain/tuios/internal/hostsync"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/units"
	"github.com/spf13/cobra"
)

type hostAddFlags struct {
	command    string
	timeout    int
	sshOptions []string
	tailnet    bool
	reposRoot  string
}

func newHostsSubcommands() []*cobra.Command {
	var add hostAddFlags

	addCmd := &cobra.Command{
		Use:   "add <name> <addr>",
		Short: "Add a machine to the [hosts] config table",
		Long: `Add a machine this daemon may ask for listings.

The name is what you type to name the machine. It accepts letters, digits, dot,
dash and underscore. The address is anything ssh understands, including an
ssh_config alias.

The change takes effect at once. A running daemon reads the config file and
opens the link. You do not have to restart it.

The link is tested at once, for a few seconds, and the result is printed. A
host that does not answer is still added. Run 'tuios hosts test NAME' when it
is awake.

The link finds tuios on the host by itself. It looks on the PATH, then at the
known install paths, then in a login shell. Add --command to run a given binary
instead. Then nothing is looked for.

To open a session on the host in this client, run
'tuios attach --host NAME SESSION', or press enter on its row in the rail.`,
		Example: `  # A machine you reach as user@host
  tuios hosts add build gaurav@buildbox

  # An ssh_config alias
  tuios hosts add work workstation

  # Run a given tuios binary on the host instead of the one the link finds
  tuios hosts add build gaurav@buildbox --command /opt/tools/tuios

  # A machine behind a jump host
  tuios hosts add lab lab-01 --ssh-option -J --ssh-option bastion`,
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: completeHostAddArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			addr := ""
			if len(args) > 1 {
				addr = args[1]
			}
			return runHostAdd(args[0], addr, add)
		},
	}
	addCmd.Flags().StringVar(&add.command, "command", "", "The tuios binary to run on the host. The link then looks for none")
	addCmd.Flags().IntVar(&add.timeout, "connect-timeout", 0, "Seconds one dial may take before the host is called unreachable (default 10)")
	addCmd.Flags().StringArrayVar(&add.sshOptions, "ssh-option", nil, "One extra argument for ssh. Repeat the flag for each one")
	addCmd.Flags().BoolVar(&add.tailnet, "tailnet", false, "Take the address from the machine of that name on your tailnet")
	addCmd.Flags().StringVar(&add.reposRoot, "repos-root", "", "Where the host keeps its checkouts, as the host reads it (e.g. ~/src). fan --host and worktree new --host look there")

	removeCmd := &cobra.Command{
		Use:     "remove <name>",
		Aliases: []string{"rm"},
		Short:   "Remove a machine from the [hosts] config table",
		Long: `Remove a machine from the [hosts] config table.

The link closes at once. A running daemon reads the config file and drops it.
You do not have to restart the daemon.

Nothing on the other machine changes. This only stops asking it for listings.`,
		Example:           `  tuios hosts remove build`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeConfiguredHosts,
		RunE: func(_ *cobra.Command, args []string) error {
			return runHostRemove(args[0])
		},
	}

	var testOpts hostTestOptions
	testCmd := &cobra.Command{
		Use:   "test <name>",
		Short: "Open one link to a host and report what happened",
		Long: `Dial one host now and report what happened.

This runs ssh itself, so it does not need a daemon and it does not use the
links a daemon already holds. When the link works, it prints which tuios binary
the link runs on the host. When the link fails, it prints what ssh said. That
is where the real reason appears: "Permission denied", "Host key verification
failed". When the link cannot find tuios on the host, it prints every place it
looked.

tuios runs ssh with BatchMode on. A link never asks for a password and never
asks about a host key. Run ssh to the machine once by hand to accept its key.

--start starts the daemon on the host when it does not run. It uses the
tuios binary the link found there, over the same ssh. When tuios is missing on
the host, --start does nothing: run 'tuios hosts sync NAME --start' to install
it and start the daemon.

When the host is reached on a Tailscale address, the command also asks
Tailscale if the path is direct or goes through a relay. A relay is slower. For
a relay, tuios lets Tailscale try for a direct path for some seconds and checks
the network of this machine. Then it says what you can do. It changes nothing.

--speed measures the link the daemon holds to the host, the way a copy uses
it: the round trip of a small call, then 64 MiB of random bytes up and 64 MiB
down. It needs the daemon and the link up.`,
		Example: `  tuios hosts test build

  # How fast a copy to build can be
  tuios hosts test build --speed

  # Start the daemon on the host if it does not run
  tuios hosts test build --start

  # See what --start would do, and change nothing
  tuios hosts test build --start --dry-run --json`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeConfiguredHosts,
		RunE: func(_ *cobra.Command, args []string) error {
			if testOpts.speed {
				return runHostSpeed(args[0], testOpts.json)
			}
			return runHostTest(args[0], testOpts)
		},
	}
	testCmd.Flags().BoolVar(&testOpts.speed, "speed", false, "Measure the daemon's link to the host: round trip, and bytes a second each way")
	testCmd.Flags().BoolVar(&testOpts.start, "start", false, "Start the daemon on the host when it does not run")
	testCmd.Flags().BoolVar(&testOpts.dryRun, "dry-run", false, "Show what --start would do and change nothing")
	addJSONFlag(testCmd, &testOpts.json)

	return []*cobra.Command{addCmd, removeCmd, testCmd, newHostsTailnetCommand(), newHostsSyncCommand(), newHostsSigninCommand(), newHostsSetupCommand()}
}

func runHostAdd(name, addr string, flags hostAddFlags) error {
	path, err := config.GetConfigPath()
	if err != nil {
		return errfmt.Errorf("cannot find the config file: %w", err)
	}
	if err := federation.ValidHostName(name); err != nil {
		return err
	}
	addr = strings.TrimSpace(addr)
	if flags.tailnet {
		found, ok := tailnetAddrFor(name)
		if !ok {
			return errfmt.Errorf("no machine called %q on your tailnet.\nRun 'tuios hosts tailnet' to see what is there", name)
		}
		if addr != "" && addr != found {
			return errfmt.Errorf("host %q was given the address %s and --tailnet, which says %s.\nPass one or the other", name, addr, found)
		}
		addr = found
	}
	if addr == "" {
		return errfmt.Errorf("host %q needs an address.\n%s", name, addrHelp())
	}
	if strings.HasPrefix(strings.TrimSpace(addr), "-") || strings.HasPrefix(strings.TrimSpace(flags.command), "-") {
		return errfmt.Errorf("host %q was not added: the address and --command may not start with a dash, because ssh would read them as options", name)
	}
	if err := federation.CheckSSHOptions(flags.sshOptions); err != nil {
		return errfmt.Errorf("host %q was not added: %w", name, err)
	}

	existing, err := config.HostsInFile(path)
	if err != nil {
		return err
	}
	prev, replaced := existing[name]
	if !replaced {
		if keys := hostsetup.UnpairedPin(name); keys != "" {
			return errfmt.Errorf("host %q was not added: a key in %s opens links as %s, and a new [hosts.%s] table lets that key in again.\nRun 'tuios hosts remove %s' to remove the key, or give the host another name", name, keys, name, name, name)
		}
	}

	entry := prev
	entry.Addr = addr
	entry.Command = flags.command
	entry.ConnectTimeout = flags.timeout
	entry.SSHOptions = flags.sshOptions
	if flags.reposRoot != "" {
		entry.ReposRoot = flags.reposRoot
	}
	note, err := config.SetHostInFile(path, name, entry)
	if err != nil {
		return err
	}
	printWriteNote(note)

	if replaced {
		fmt.Printf("Host %s now points at %s.\n", name, addr)
	} else {
		fmt.Printf("Host %s is added. Its address is %s.\n", name, addr)
	}
	if applyHostNow(name) {
		fmt.Println("A running daemon opens the link now. No restart is needed.")
	}
	probeAddedHost(name)
	return nil
}

const hostAddProbeTimeout = 5 * time.Second

func probeAddedHost(name string) {
	host, err := resolveConfiguredHost(name)
	if err != nil {
		return
	}
	if host.ConnectTimeout <= 0 || host.ConnectTimeout > hostAddProbeTimeout {
		host.ConnectTimeout = hostAddProbeTimeout
	}
	r, err := dialHostOnce(host, hostAddProbeTimeout+hostTestGrace)
	if err != nil {
		fmt.Printf("Run 'tuios hosts test %s' to see whether the link works.\n", name)
		return
	}
	if err := printHostTest(r); err != nil {
		fmt.Printf("The host stays in the config file. Run 'tuios hosts test %s' when it is ready.\n", name)
	}
}

func runHostRemove(name string) error {
	path, err := config.GetConfigPath()
	if err != nil {
		return errfmt.Errorf("cannot find the config file: %w", err)
	}
	n := 0
	for _, keys := range hostsetup.AuthorizedKeysFiles() {
		got, err := hostsetup.RemoveAuthorizedKeys(keys, name)
		if err != nil {
			return errfmt.Errorf("cannot remove the ssh key of %s from %s: %w. Nothing more was removed. Fix the file, then run 'tuios hosts remove %s' again", name, keys, err, name)
		}
		if got > 0 {
			fmt.Printf("The ssh key of %s that tuios added is removed from ~/.ssh/%s.\n", name, filepath.Base(keys))
		}
		n += got
	}
	removed, err := config.RemoveHostFromFile(path, name)
	if err != nil {
		return err
	}
	if !removed {
		if n > 0 {
			return nil
		}
		return errfmt.Errorf("no host is named %q. Run 'tuios hosts' to see the names", name)
	}
	framecache.RemoveHost(name)
	fmt.Printf("Host %s is removed. A running daemon closes the link now.\n", name)
	return nil
}

const hostTestBudget = 20 * time.Second

const hostTestGrace = 3 * time.Second

type hostTestOptions struct {
	speed  bool
	start  bool
	dryRun bool
	json   bool
}

type hostTestResult struct {
	federation.HostReport
	Before       federation.Status `json:"before,omitempty"`
	Action       string            `json:"action,omitempty"`
	StartCommand string            `json:"start_command,omitempty"`
	Error        string            `json:"error,omitempty"`

	Check *federation.RouteCheck `json:"route_check,omitempty"`
}

const (
	testActionStarted   = "daemon started"
	testActionWould     = "would start daemon"
	testActionNone      = "none"
	testActionStartFail = "start failed"
)

func runHostTest(name string, opts hostTestOptions) error {
	host, err := resolveConfiguredHost(name)
	if err != nil {
		return err
	}
	r, err := dialHostOnce(host, hostTestBudget)
	if err != nil {
		return err
	}
	res := hostTestResult{HostReport: r}
	if r.Status == federation.StatusNoDaemon {
		res.StartCommand = remoteStartCommand(r.Command)
	}

	var startErr error
	if opts.start {
		startErr = startHostDaemon(host, &res, opts.dryRun)
		if startErr != nil {
			res.Error = startErr.Error()
		}
	}

	if opts.json {
		if res.Status == federation.StatusUp {
			res.Check = checkHostRoute(io.Discard, host)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			return err
		}
		switch {
		case startErr != nil:
			return &diagnosticError{What: startErr.Error(), Status: 1}
		case res.Action == testActionWould, res.Status == federation.StatusUp:
			return nil
		}
		return &diagnosticError{What: fmt.Sprintf("Host %s is %s.", res.Host, res.Status), Status: 1}
	}

	if res.Action == testActionStarted {
		fmt.Printf("%s  %s  %s\n", r.Host, r.Addr, r.Status)
		fmt.Printf("No daemon ran on the host. tuios started one with this command: %s\n", res.StartCommand)
	}
	err = writeHostTest(os.Stdout, res.HostReport, opts.start)
	switch res.Action {
	case testActionWould:
		fmt.Printf("--start would run this command on the host: %s\n", res.StartCommand)
		fmt.Println("This is a dry run. Nothing is changed.")
		return startErr
	case testActionNone:
		fmt.Println("The daemon runs. --start did nothing.")
	}
	if startErr != nil {
		return startErr
	}
	if res.Status == federation.StatusUp {
		writeHostRoute(os.Stdout, r.Host, checkHostRoute(os.Stdout, host))
	}
	return err
}

func startHostDaemon(host federation.Host, res *hostTestResult, dryRun bool) error {
	switch res.Status {
	case federation.StatusUp:
		res.Action = testActionNone
		return nil
	case federation.StatusNoDaemon:
	case federation.StatusNoBinary:
		return &diagnosticError{
			What: fmt.Sprintf("tuios is missing on %s, so --start did not start a daemon.", res.Host),
			Fix:  fmt.Sprintf("run 'tuios hosts sync %s --start' to install tuios and start the daemon", res.Host),
		}
	default:
		return nil
	}
	arg, ok := hostsync.CommandArg(res.Command)
	if !ok || arg == "-" {
		return &diagnosticError{
			What: fmt.Sprintf("The link runs %q on %s, which is not one path, so --start cannot run it.", res.Command, res.Host),
			Fix:  "run the start command on the host: " + res.StartCommand,
		}
	}
	if dryRun {
		res.Action = testActionWould
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), syncRestartTimeout)
	defer cancel()
	if err := hostsync.StartDaemonWith(ctx, hostsync.SSHRunner{Host: host}, arg, res.Command); err != nil {
		res.Action = testActionStartFail
		return err
	}
	res.Action = testActionStarted
	res.Before = res.Status
	var after federation.HostReport
	for range 3 {
		var err error
		after, err = dialHostOnce(host, hostTestBudget)
		if err != nil {
			return err
		}
		if after.Status == federation.StatusUp {
			break
		}
		time.Sleep(time.Second)
	}
	res.HostReport = after
	if after.Status != federation.StatusUp {
		return errfmt.Errorf("start-server ran on %s, and the link still reports %s", res.Host, after.Status)
	}
	return nil
}

func remoteStartCommand(binary string) string {
	if binary == "" {
		binary = "tuios"
	}
	return binary + " start-server"
}

func dialHostOnce(host federation.Host, budget time.Duration) (federation.HostReport, error) {
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	return hostsetup.DialOnce(ctx, host, version)
}

func printHostTest(r federation.HostReport) error {
	return writeHostTest(os.Stdout, r, false)
}

func writeHostTest(w io.Writer, r federation.HostReport, starting bool) error {
	fmt.Fprintf(w, "%s  %s  %s\n", r.Host, r.Addr, r.Status)
	if r.Status == federation.StatusApproval {
		gate := federation.SSHGate{Kind: federation.GateTailscaleCheck, URL: r.ApprovalURL}
		fmt.Fprintln(w, gate.Sentence())
		return errfmt.Errorf("host %s waits for a Tailscale approval", r.Host)
	}
	if r.Reason != "" && !(r.Status == federation.StatusUp && r.Reason == "The host is answering.") {
		fmt.Fprintln(w, r.Reason)
	}
	const upgrade = "Upgrade tuios on one of the two machines."
	if r.Detail != "" && !(r.Status == federation.StatusIncompatible && r.Detail == upgrade) {
		fmt.Fprintf(w, "  the link reported: %s\n", r.Detail)
	}
	switch r.Status {
	case federation.StatusUp:
		version := r.DaemonVersion
		if version == "" {
			version = "unknown"
		}
		fmt.Fprintf(w, "The host answers. It runs tuios %s and holds %s.\n", version, plural.Count(r.Sessions, "session"))
		if r.Command != "" {
			fmt.Fprintf(w, "The link runs %s on the host.\n", r.Command)
		}
		return nil
	case federation.StatusNoDaemon:
		if !starting {
			fmt.Fprintln(w, "To start the daemon, run this command on the host:")
			fmt.Fprintf(w, "  %s\n", remoteStartCommand(r.Command))
			fmt.Fprintln(w, "Or start it from this machine:")
			fmt.Fprintf(w, "  tuios hosts test %s --start\n", r.Host)
		}
	case federation.StatusNoBinary:
		fmt.Fprintln(w, "The link looked on the PATH, in a login shell, and at these paths:")
		for _, c := range federation.RemoteBinaryCandidates() {
			fmt.Fprintf(w, "  %s\n", c)
		}
		fmt.Fprintf(w, "Install tuios on the host. 'tuios hosts sync %s --start' installs it and starts the daemon.\n", r.Host)
		fmt.Fprintf(w, "If tuios is somewhere else, run 'tuios hosts add %s %s --command PATH'.\n", r.Host, r.Addr)
	case federation.StatusIncompatible:
		fmt.Fprintln(w, upgrade)
	default:
		if r.Fix != "" {
			fmt.Fprintln(w, r.Fix)
		} else if g := federation.ParseSSHGate(r.Detail); g == nil || g.Kind != federation.GateTailscalePolicy {
			fmt.Fprintln(w, "Run ssh to the machine by hand to see the whole error.")
		}
	}
	if r.Status == federation.StatusNoBinary {
		return errfmt.Errorf("host %s has no tuios that the link can find", r.Host)
	}
	return errfmt.Errorf("host %s is %s", r.Host, r.Status)
}

func addrHelp() string {
	var b strings.Builder
	b.WriteString("An address is anything ssh understands, for example user@machine.")
	if aliases := federation.ReadSSHAliases(federation.UserSSHConfigPath()); len(aliases) > 0 {
		b.WriteString("\nYour ssh config names these machines:\n  ")
		b.WriteString(strings.Join(aliases, "\n  "))
	}
	if addrs := tailnetAddrs(); len(addrs) > 0 {
		b.WriteString("\nYour tailnet has these machines:\n  ")
		b.WriteString(strings.Join(addrs, "\n  "))
		b.WriteString("\nAdd one by name with 'tuios hosts add NAME --tailnet'.")
	}
	return b.String()
}

func completeHostAddArgs(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) != 1 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	candidates := append(federation.ReadSSHAliases(federation.UserSSHConfigPath()), tailnetAddrs()...)
	if len(candidates) == 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return candidates, cobra.ShellCompDirectiveNoFileComp
}

func completeConfiguredHosts(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) != 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	path, err := config.GetConfigPath()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	hosts, err := config.HostsInFile(path)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(hosts))
	for n := range hosts {
		names = append(names, n)
	}
	sort.Strings(names)
	return names, cobra.ShellCompDirectiveNoFileComp
}

func applyHostNow(name string) bool {
	if applyHost(name) {
		return true
	}
	fmt.Println(configWaitsNote)
	return false
}

func applyHost(name string) bool {
	client, err := dialVerb()
	if err != nil {
		return true
	}
	defer func() { _ = client.Close() }()
	_, err = client.Call("apply-config", map[string]any{"host": name})
	return err == nil
}

const configWaitsNote = "The running daemon applies this change after tuios config apply from a terminal outside tuios, or a daemon restart."

func describeConfigApplied(raw []byte) string {
	var res struct {
		Mode          string   `json:"mode"`
		DefaultGrants []string `json:"default_grants"`
		Changes       []string `json:"changes"`
		DroppedKeys   []string `json:"dropped_keys"`
		Notices       []string `json:"notices"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return "The daemon applied config.toml.\n"
	}
	var b strings.Builder
	b.WriteString("The daemon applied config.toml.\n")
	if len(res.Changes) == 0 {
		b.WriteString("Nothing changed.\n")
	}
	for _, c := range res.Changes {
		b.WriteString(plainLine(c))
		b.WriteString("\n")
	}
	grants := "no grants"
	if len(res.DefaultGrants) > 0 {
		grants = strings.Join(res.DefaultGrants, ", ")
	}
	fmt.Fprintf(&b, "Mode %s: a pane started with no grants of its own holds %s.\n", plainLine(res.Mode), plainLine(grants))
	if len(res.DroppedKeys) > 0 {
		fmt.Fprintf(&b, "tuios cannot read %s:\n", plural.CountAs(len(res.DroppedKeys), "key", "keys"))
		for _, d := range res.DroppedKeys {
			b.WriteString("  ")
			b.WriteString(plainLine(d))
			b.WriteString("\n")
		}
	}
	for _, n := range res.Notices {
		b.WriteString(plainLine(n))
		b.WriteString("\n")
	}

	return b.String()
}

func runHostSpeed(name string, jsonOut bool) error {
	if err := requireDaemon(); err != nil {
		return reportVerbError(err, jsonOut)
	}
	ctl, err := dialVerb()
	if err != nil {
		return reportVerbError(err, jsonOut)
	}
	defer func() { _ = ctl.Close() }()
	host, err := resolveConfiguredHost(name)
	if err != nil {
		return reportVerbError(err, jsonOut)
	}
	if !jsonOut {
		fmt.Printf("Measuring the link to %s: 64 MiB each way...\n", name)
	}
	raw, err := ctl.CallWithTimeout("host-speed-test", map[string]any{"host": name}, 11*time.Minute)
	if err != nil {
		return reportVerbError(explainVerbError("host-speed-test", err), jsonOut)
	}
	var r struct {
		Host  string  `json:"host"`
		Bytes int64   `json:"bytes"`
		RTT   float64 `json:"rtt_ms"`
		Up    float64 `json:"up"`
		Down  float64 `json:"down"`
	}
	if err := jsonx.Unmarshal(raw, &r); err != nil {
		return err
	}
	if jsonOut {
		var v any
		_ = jsonx.Unmarshal(raw, &v)
		outputJSON(v)
		return nil
	}
	fmt.Printf("%s: round trip %.1f ms, up %s/s, down %s/s (%s each way, random bytes).\n", r.Host, r.RTT, units.Bytes(int64(r.Up)), units.Bytes(int64(r.Down)), units.Bytes(r.Bytes))
	writeHostRoute(os.Stdout, r.Host, checkHostRoute(os.Stdout, host))
	return nil
}
