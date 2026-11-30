package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/herdrcli"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/procsetup"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

// tuios plugins: the plugins tuios runs, native (tuios-plugin.toml) and herdr
// (herdr-plugin.toml). docs/PLUGINS.md is the contract. See internal/herdrplugin for
// where plugins are found and internal/session/plugin_host.go for what runs.
//
// list and info read the files and need no daemon. enable, disable, link and
// unlink change [plugins] in config.toml. With a daemon running they go
// through the daemon, which applies the change at once and refuses it from a
// pane. run, open and log need the daemon.

func newPluginsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "plugins",
		Aliases: []string{"plugin"},
		Short:   "Install, list and run plugins",
		Long: `Install, list and run plugins. A plugin is a folder with a manifest: tuios-plugin.toml for a tuios plugin, or herdr-plugin.toml for a herdr plugin.

An enabled plugin runs its commands with your rights, outside every pane. Grants limit what a plugin can ask of tuios. Grants are not a sandbox: a plugin can read your files and run any program. Install only plugins you trust.

tuios finds plugins in five places: the folders [plugins] dirs names, the tuios plugins folder, plugins.lock, herdr's plugins.json and herdr's managed checkouts. Finding a plugin runs nothing. A plugin runs only after you enable it. tuios plugins install enables the plugin it installs. tuios plugins uninstall removes it.

You must run install, update, uninstall, approve, enable, disable, link, unlink and build from a terminal outside tuios. To write a plugin, read docs/PLUGINS.md or run tuios --skill plugins.`,
	}
	cmd.AddCommand(newPluginsListCommand(), newPluginsInfoCommand(),
		newPluginsEnableCommand(true), newPluginsEnableCommand(false),
		newPluginsInstallCommand(), newPluginsUpdateCommand(), newPluginsUninstallCommand(), newPluginsApproveCommand(),
		newPluginsLinkCommand(), newPluginsUnlinkCommand(), newPluginsBuildCommand(),
		newPluginsRunCommand(), newPluginsOpenCommand(), newPluginsLogCommand(),
		newPluginsNewCommand(), newPluginsCheckCommand(), newPluginsDevCommand(), newPluginsStatsCommand())
	return cmd
}

// pluginsConfigPath is config.toml.
func pluginsConfigPath() (string, error) {
	return config.GetConfigPath()
}

// discoverPlugins lists the plugins as config.toml says.
func discoverPlugins() ([]herdrplugin.Entry, string, error) {
	return procsetup.Plugins()
}

// inPane reports whether this command runs inside a tuios pane.
func inPane() bool {
	return os.Getenv(envvars.PaneID) != "" || os.Getenv(envvars.WindowID) != ""
}

// confirmToken is the token of the person's Yes to this command's change,
// asked for from a pane by paneConfirm. pluginCall passes it to the daemon.
var confirmToken string

// paneConfirm asks the person whether this command may make its change,
// when it runs inside a tuios pane. The daemon shows a dialog at the
// attached clients, with the plugin as the daemon reads it from id or the
// folder path, and only a key the person presses there answers it
// (internal/session/plugin_confirm.go). Outside a pane it asks nothing.
// The error says what happened and what to do.
func paneConfirm(change, id, path, source string) error {
	if !inPane() {
		return nil
	}
	params := map[string]any{"change": change}
	if id != "" {
		params["plugin_id"] = id
	}
	if path != "" {
		params["path"] = path
	}
	if source != "" {
		params["source"] = source
	}
	client, err := dialVerb()
	if err != nil {
		return errfmt.Errorf("tuios plugins %s runs inside a tuios pane, so it asks the person in a dialog, and the daemon cannot be reached: %w. Run the command from a terminal outside tuios", change, err)
	}
	defer func() { _ = client.Close() }()
	fmt.Fprintln(os.Stderr, "This command runs inside a tuios pane. tuios asks the person in a dialog at an attached client. Waiting for the answer.")
	raw, err := client.CallWithTimeout("plugin-confirm", params, session.PluginConfirmWait+15*time.Second)
	var refused *session.VerbCallError
	if errors.As(err, &refused) && refused.Code == session.ErrVerbForbidden {
		// The daemon's refusal says what happened and what to do.
		// The error printer adds the full stop.
		return errors.New(strings.TrimSuffix(refused.Message, "."))
	}
	if err != nil {
		return explainVerbError("plugin-confirm", err)
	}
	var res struct {
		Token string `json:"token"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("the daemon's answer cannot be read: %w", err)
	}
	confirmToken = res.Token
	fmt.Fprintln(os.Stderr, "The person said yes.")
	return nil
}

// errFromPane is the refusal of a trust change from inside a pane.
func errFromPane(what string) error {
	return errfmt.Errorf("tuios plugins %s is for the person, and this command runs inside a tuios pane. Nothing was changed. Run it from a terminal outside tuios", what)
}

// pluginCall sends one plugin method to the daemon's herdr socket. ok is
// false when no daemon runs.
func pluginCall(method string, params map[string]any, timeout time.Duration) (map[string]any, bool, error) {
	path, err := herdrSocketPath()
	if err != nil {
		return nil, false, err
	}
	if confirmToken != "" {
		params["confirm_token"] = confirmToken
	}
	resp, err := herdrcli.Request(path, method, params, timeout)
	if err != nil {
		if herdrcli.NotRunning(err) {
			return nil, false, nil
		}
		return nil, false, errfmt.Errorf("%s: %v", method, err)
	}
	if e, ok := resp["error"].(map[string]any); ok {
		return nil, true, errfmt.Errorf("%v (%v)", e["message"], e["code"])
	}
	result, _ := resp["result"].(map[string]any)
	return result, true, nil
}

// needDaemon is pluginCall for a method that has no meaning without one.
func needDaemon(method string, params map[string]any, timeout time.Duration) (map[string]any, error) {
	res, running, err := pluginCall(method, params, timeout)
	if err != nil {
		return nil, err
	}
	if !running {
		return nil, errors.New("no tuios daemon is running. Run tuios start-server, then try again")
	}
	return res, nil
}

func printJSONValue(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func entryState(e herdrplugin.Entry) string {
	switch {
	case e.Err != nil && e.Plugin != nil && e.Plugin.Approval == herdrplugin.ApprovalWaiting:
		return "waiting for approval"
	case e.Err != nil && e.Plugin != nil && e.Plugin.Approval == herdrplugin.ApprovalDenied:
		return "denied"
	case e.Err != nil:
		return "error"
	case e.Enabled:
		return "on"
	}
	return "off"
}

func newPluginsListCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the plugins tuios finds",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, _, err := discoverPlugins()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if entries == nil {
					entries = []herdrplugin.Entry{}
				}
				return printJSONValue(out, entries)
			}
			if len(entries) == 0 {
				fmt.Fprintln(out, "No plugins found. Run tuios plugins install SOURCE, or tuios plugins link DIR.")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tSTATE\tFROM\tVERSION\tSOURCE\tCOMMIT\tNAME\tREASON")
			for _, e := range entries {
				source, commit := "", ""
				if e.Lock != nil {
					source = listedSource(e.Lock)
					if !e.Lock.Release() {
						commit = e.Lock.Commit[:min(12, len(e.Lock.Commit))]
					}
				}
				name, ver := "", ""
				if e.Plugin != nil {
					name, ver = e.Plugin.Name, e.Plugin.Version
				}
				reason := ""
				if e.Err != nil {
					reason = e.Err.Msg
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", e.ID, entryState(e), e.Origin, ver, source, commit, name, reason)
			}
			return tw.Flush()
		},
	}
	addJSONFlag(cmd, &asJSON)
	return cmd
}

func newPluginsInfoCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "info ID",
		Short: "Show what a plugin contains and what tuios runs of it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entries, _, err := discoverPlugins()
			if err != nil {
				return err
			}
			var found *herdrplugin.Entry
			for i := range entries {
				if entries[i].ID == args[0] {
					found = &entries[i]
					break
				}
			}
			if found == nil {
				return errfmt.Errorf("no plugin has the id %s. Run tuios plugins list to see the ids", args[0])
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return printJSONValue(out, found)
			}
			printPluginInfo(out, *found)
			return nil
		},
	}
	addJSONFlag(cmd, &asJSON)
	return cmd
}

func printPluginInfo(w io.Writer, e herdrplugin.Entry) {
	fmt.Fprintf(w, "%s\n", e.ID)
	fmt.Fprintf(w, "  state     %s\n", entryState(e))
	fmt.Fprintf(w, "  from      %s\n", e.Origin)
	fmt.Fprintf(w, "  manifest  %s\n", e.Path)
	if e.Err != nil {
		fmt.Fprintf(w, "  error     %s: %s\n", e.Err.Code, e.Err.Msg)
	}
	p := e.Plugin
	if p == nil {
		return
	}
	fmt.Fprintf(w, "  name      %s %s\n", p.Name, p.Version)
	if p.Description != "" {
		fmt.Fprintf(w, "  about     %s\n", p.Description)
	}
	if p.Platforms != nil {
		fmt.Fprintf(w, "  platforms %s\n", strings.Join(p.Platforms, ", "))
	}
	if p.Format == herdrplugin.FormatTuios {
		fmt.Fprintf(w, "  grants    asks %s, holds %s\n", cmp.Or(strings.Join(p.Grants, ","), "none"), cmp.Or(strings.Join(p.Held, ","), "none"))
	}
	for _, warn := range p.Warnings {
		fmt.Fprintf(w, "  warning   %s\n", warn)
	}
	section := func(title string, n int) bool {
		if n == 0 {
			return false
		}
		fmt.Fprintf(w, "\n%s:\n", title)
		return true
	}
	if section("Build commands (run only by tuios plugins install and tuios plugins build)", len(p.Build)) {
		for _, b := range p.Build {
			fmt.Fprintf(w, "  %s\n", strings.Join(b.Command, " "))
		}
	}
	if section("Startup commands (run when the daemon starts)", len(p.Startup)) {
		for _, s := range p.Startup {
			fmt.Fprintf(w, "  %s\n", strings.Join(s.Command, " "))
		}
	}
	if section("Actions", len(p.Actions)) {
		for _, a := range p.Actions {
			fmt.Fprintf(w, "  %-20s %s\n", a.ID, a.Title)
		}
	}
	if section("Panes", len(p.Panes)) {
		for _, x := range p.Panes {
			fmt.Fprintf(w, "  %-20s %s (%s)\n", x.ID, x.Title, x.Placement)
		}
	}
	if section("Event hooks", len(p.Events)) {
		for _, ev := range p.Events {
			fmt.Fprintf(w, "  %-26s %s\n", ev.On, strings.Join(ev.Command, " "))
		}
	}
	if section("Link handlers (tuios does not run these yet)", len(p.LinkHandlers)) {
		for _, h := range p.LinkHandlers {
			fmt.Fprintf(w, "  %-20s %s -> %s\n", h.ID, h.Pattern, h.Action)
		}
	}
}

func newPluginsEnableCommand(on bool) *cobra.Command {
	use, short, method := "disable ID", "Stop running a plugin", "plugin.disable"
	if on {
		use, short, method = "enable ID", "Run a plugin: its startup, actions, panes and event hooks", "plugin.enable"
	}
	verb := strings.Fields(use)[0]
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			entries, path, err := discoverPlugins()
			if err != nil {
				return err
			}
			e := herdrplugin.Find(entries, id)
			if e == nil {
				return errfmt.Errorf("no plugin has the id %s. Run tuios plugins list to see the ids", id)
			}
			if on && e.Plugin == nil {
				return errfmt.Errorf("the plugin %s cannot be enabled: %s", id, e.Err.Msg)
			}
			if err := paneConfirm(verb, id, "", ""); err != nil {
				return err
			}
			_, running, err := pluginCall(method, map[string]any{"plugin_id": id}, 10*time.Second)
			if err != nil {
				return err
			}
			if !running {
				if _, err := config.SetPluginEnabledInFile(path, id, on); err != nil {
					return err
				}
			}
			out := cmd.OutOrStdout()
			if on {
				fmt.Fprintf(out, "The plugin %s is enabled. It runs with your rights.\n", id)
				if !running {
					fmt.Fprintln(out, "It starts with the next tuios daemon.")
				}
			} else {
				fmt.Fprintf(out, "The plugin %s is disabled. Its processes are stopped.\n", id)
			}
			return nil
		},
	}
}

func newPluginsLinkCommand() *cobra.Command {
	var enable bool
	cmd := &cobra.Command{
		Use:   "link DIR",
		Short: "Add a plugin folder to [plugins] dirs",
		Long:  "Add a plugin folder to [plugins] dirs. The plugin is listed and stays off. Add --enable to enable it too.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, perr := herdrplugin.Load(args[0])
			if perr != nil {
				return errfmt.Errorf("the plugin cannot be read: %s", perr.Msg)
			}
			if err := paneConfirm("link", p.PluginID, p.PluginRoot, ""); err != nil {
				return err
			}
			_, running, err := pluginCall("plugin.link", map[string]any{"path": p.PluginRoot, "enabled": enable}, 10*time.Second)
			if err != nil {
				return err
			}
			if !running {
				path, err := pluginsConfigPath()
				if err != nil {
					return err
				}
				if _, err := config.AddPluginDirInFile(path, p.PluginRoot); err != nil {
					return err
				}
				if enable {
					if _, err := config.SetPluginEnabledInFile(path, p.PluginID, true); err != nil {
						return err
					}
				}
			}
			state := "It is off. Run tuios plugins enable " + p.PluginID + " to run it."
			if enable {
				state = "It is enabled and runs with your rights."
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Linked %s from %s. %s\n", p.PluginID, p.PluginRoot, state)
			return nil
		},
	}
	cmd.Flags().BoolVar(&enable, "enable", false, "Enable the plugin too")
	return cmd
}

func newPluginsUnlinkCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "unlink ID",
		Short: "Remove a linked plugin folder, disable the plugin and close its panes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			if err := paneConfirm("unlink", id, "", ""); err != nil {
				return err
			}
			res, running, err := pluginCall("plugin.unlink", map[string]any{"plugin_id": id}, 30*time.Second)
			if err != nil {
				return err
			}
			if !running {
				entries, path, err := discoverPlugins()
				if err != nil {
					return err
				}
				for _, e := range entries {
					if e.ID == id && e.Origin == herdrplugin.OriginConfig {
						cfg, _ := config.PluginsInFile(path)
						for _, dir := range cfg.Dirs {
							if abs, _ := filepath.Abs(dir); abs == filepath.Dir(e.Path) || dir == filepath.Dir(e.Path) || dir == e.Path {
								if _, err := config.RemovePluginDirInFile(path, dir); err != nil {
									return err
								}
							}
						}
					}
				}
				if _, err := config.SetPluginEnabledInFile(path, id, false); err != nil {
					return err
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "The plugin %s is unlinked and disabled.\n", id)
			if n, ok := res["panes_closed"].(json.Number); ok && n.String() != "0" {
				fmt.Fprintf(cmd.OutOrStdout(), "Panes closed: %s.\n", n)
			}
			return nil
		},
	}
}

func newPluginsBuildCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "build ID",
		Short: "Run a plugin's build commands",
		Long:  "Run the [[build]] commands of a plugin in its folder, one at a time. Each command is printed before it runs. Nothing else runs build commands.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entries, _, err := discoverPlugins()
			if err != nil {
				return err
			}
			e := herdrplugin.Find(entries, args[0])
			if e == nil || e.Plugin == nil {
				return errfmt.Errorf("no plugin with the id %s can be read. Run tuios plugins list to see the ids", args[0])
			}
			if err := paneConfirm("build", e.ID, "", ""); err != nil {
				return err
			}
			path, err := pluginsConfigPath()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			return runPluginBuild(ctx, cmd, e.Plugin, herdrplugin.DefaultDirs(path, nil))
		},
	}
}

// buildEnv drops the variables herdr drops for a build: the ones that name
// a server, a pane or a plugin.
func buildEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "HERDR_") || strings.HasPrefix(k, "TUIOS_PANE") || k == envvars.WindowID || k == envvars.Session {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func newPluginsRunCommand() *cobra.Command {
	var wait bool
	cmd := &cobra.Command{
		Use:   "run ID ACTION",
		Short: "Run an action of an enabled plugin",
		Long:  "Run an action of an enabled plugin. The daemon runs it outside every pane. With --wait, the command waits for the action to end and prints its output.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := needDaemon("plugin.action.invoke", map[string]any{
				"plugin_id": args[0], "action_id": args[1],
				"context": map[string]any{"invocation_source": "cli"},
			}, 10*time.Second)
			if err != nil {
				return err
			}
			log, _ := res["log"].(map[string]any)
			id, _ := log["log_id"].(string)
			out := cmd.OutOrStdout()
			if !wait {
				fmt.Fprintf(out, "Started %s.%s as %s. Run tuios plugins log %s to see its output.\n", args[0], args[1], id, args[0])
				return nil
			}
			for {
				time.Sleep(100 * time.Millisecond)
				res, err := needDaemon("plugin.log.list", map[string]any{"plugin_id": args[0], "limit": 200}, 10*time.Second)
				if err != nil {
					return err
				}
				logs, _ := res["logs"].([]any)
				for _, l := range logs {
					m, _ := l.(map[string]any)
					if m["log_id"] != id || m["status"] == "running" {
						continue
					}
					if s, _ := m["stdout"].(string); s != "" {
						fmt.Fprint(out, s)
					}
					if s, _ := m["stderr"].(string); s != "" {
						fmt.Fprint(cmd.ErrOrStderr(), s)
					}
					if m["status"] != "succeeded" {
						return errfmt.Errorf("the action failed: exit code %v %v", m["exit_code"], m["error"])
					}
					return nil
				}
			}
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "Wait for the action to end and print its output")
	return cmd
}

func newPluginsOpenCommand() *cobra.Command {
	var placement string
	cmd := &cobra.Command{
		Use:   "open ID PANE",
		Short: "Open a pane of an enabled plugin",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			params := map[string]any{"plugin_id": args[0], "entrypoint": args[1], "focus": true}
			if placement != "" {
				params["placement"] = placement
			}
			res, err := needDaemon("plugin.pane.open", params, 30*time.Second)
			if err != nil {
				return err
			}
			if pid, ok := dig(res, "plugin_pane", "pane", "pane_id").(string); ok {
				fmt.Fprintf(cmd.OutOrStdout(), "Opened %s.%s in pane %s.\n", args[0], args[1], pid)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Opened %s.%s.\n", args[0], args[1])
			return nil
		},
	}
	cmd.Flags().StringVar(&placement, "placement", "", "Where the pane opens: overlay, popup, split, tab or zoomed. Omit for the plugin's choice")
	return cmd
}

func dig(m map[string]any, path ...string) any {
	var v any = m
	for _, p := range path {
		mm, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = mm[p]
	}
	return v
}

func newPluginsLogCommand() *cobra.Command {
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "log [ID]",
		Short: "Show the last runs of plugin commands and their output",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			params := map[string]any{"limit": limit}
			if len(args) == 1 {
				params["plugin_id"] = args[0]
			}
			res, err := needDaemon("plugin.log.list", params, 10*time.Second)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return printJSONValue(out, res["logs"])
			}
			logs, _ := res["logs"].([]any)
			if len(logs) == 0 {
				fmt.Fprintln(out, "No plugin commands ran yet.")
				return nil
			}
			for _, l := range logs {
				m, _ := l.(map[string]any)
				what := m["action_id"]
				if what == nil {
					what = m["event"]
				}
				fmt.Fprintf(out, "%v %v %v %v", m["log_id"], m["plugin_id"], what, m["status"])
				if c, ok := m["exit_code"]; ok {
					fmt.Fprintf(out, " exit %v", c)
				}
				fmt.Fprintln(out)
				for _, k := range []string{"stdout", "stderr", "error"} {
					if s, _ := m[k].(string); strings.TrimSpace(s) != "" {
						fmt.Fprintf(out, "  %s: %s\n", k, strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n    "))
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 50, "How many runs to show, from 1 to 200")
	addJSONFlag(cmd, &asJSON)
	return cmd
}

// pluginConfigDir makes and returns a plugin's HERDR_PLUGIN_CONFIG_DIR, for
// herdr plugin config-dir.
func pluginConfigDir(id string) (string, error) {
	n, ok := herdrplugin.NormalizeID(id)
	if !ok {
		return "", errfmt.Errorf("invalid plugin id %q", id)
	}
	path, err := pluginsConfigPath()
	if err != nil {
		return "", err
	}
	dirs := herdrplugin.DefaultDirs(path, nil)
	if err := dirs.EnsureUserDirs(n); err != nil {
		return "", err
	}
	return dirs.ConfigDir(n), nil
}

func newPluginsStatsCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Show what each plugin costs: processes, memory and runs",
		Long:  "Show each enabled plugin's processes and memory now, and how many commands it ran since the daemon started, with their total time. A plugin that runs often or holds much memory shows here. Memory is not shown on macOS.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := needDaemon("plugin.stats", nil, 10*time.Second)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return printJSONValue(out, res["plugins"])
			}
			rows, _ := res["plugins"].([]any)
			if len(rows) == 0 {
				fmt.Fprintln(out, "No plugin is enabled, and no plugin ran since the daemon started.")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tPROCESSES\tMEMORY\tRUNS\tRUN TIME\tLAST RUN")
			now := time.Now()
			for _, r := range rows {
				m, _ := r.(map[string]any)
				num := func(k string) int64 {
					n, _ := m[k].(json.Number)
					v, _ := n.Int64()
					return v
				}
				mem := "-"
				if known, _ := m["rss_known"].(bool); known {
					mem = units.Bytes(num("rss_bytes"))
				}
				last := "never"
				if ms := num("last_unix_ms"); ms > 0 {
					last = now.Sub(time.UnixMilli(ms)).Truncate(time.Second).String() + " ago"
				}
				fmt.Fprintf(tw, "%v\t%d\t%s\t%d\t%s\t%s\n", m["plugin_id"], num("processes"), mem, num("runs"), (time.Duration(num("busy_ms")) * time.Millisecond).Truncate(time.Millisecond), last)
			}
			return tw.Flush()
		},
	}
	addJSONFlag(cmd, &asJSON)
	return cmd
}
