package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

type hostSwitch struct {
	use, short, long, example string
	verb                      string
	params                    func(host string) map[string]any
	done                      func(host string) string
}

func newHostSwitchCommands() []*cobra.Command {
	switches := []hostSwitch{
		{
			use:   "disconnect <name>",
			short: "Close the link to a host until you connect it again",
			long: `Close the link to a host and keep it closed.

The host stays in the [hosts] table. tuios does not dial it until you run
'tuios hosts connect NAME'. The daemon keeps this state, so it works with a
config file you cannot edit, and it stays after a daemon restart.

Windows that run on the host lose their link. Mail for the host waits here.`,
			example: "  tuios hosts disconnect build",
			verb:    "disconnect-host",
			done: func(h string) string {
				return "Disconnected " + h + ". Run 'tuios hosts connect " + h + "' to connect it again."
			},
		},
		{
			use:     "connect <name>",
			short:   "Open the link to a host that you disconnected",
			long:    "Open the link to a host that 'tuios hosts disconnect' closed. The link dials at once.",
			example: "  tuios hosts connect build",
			verb:    "connect-host",
			done:    func(h string) string { return "Connecting to " + h + "." },
		},
		{
			use:   "mute <name>",
			short: "Keep a host's finished and errored agents out of the Inbox",
			long: `Mute a host in the Inbox. The link stays up.

The finished, errored and mail rows of the host's agents stay out of the
Inbox, its counts and its badge. Approvals, plans and questions still come
through. The daemon keeps this state until you unmute the host.`,
			example: "  tuios hosts mute build",
			verb:    "mute-host",
			params:  func(h string) map[string]any { return map[string]any{"host": h, "muted": true} },
			done: func(h string) string {
				return "Muted " + h + " in the Inbox. Questions and approvals still come through."
			},
		},
		{
			use:     "unmute <name>",
			short:   "Show all of a host's rows in the Inbox again",
			long:    "Unmute a host that 'tuios hosts mute' muted. Its rows come back to the Inbox.",
			example: "  tuios hosts unmute build",
			verb:    "mute-host",
			params:  func(h string) map[string]any { return map[string]any{"host": h, "muted": false} },
			done:    func(h string) string { return "Unmuted " + h + "." },
		},
	}
	out := make([]*cobra.Command, 0, len(switches))
	for _, sw := range switches {
		var asJSON bool
		cmd := &cobra.Command{
			Use:               sw.use,
			Short:             sw.short,
			Long:              sw.long,
			Example:           sw.example,
			Args:              cobra.ExactArgs(1),
			ValidArgsFunction: completeConfiguredHosts,
			RunE: func(_ *cobra.Command, args []string) error {
				return runHostSwitch(os.Stdout, sw, args[0], asJSON)
			},
		}
		addJSONFlag(cmd, &asJSON)
		out = append(out, cmd)
	}
	return out
}

func runHostSwitch(w io.Writer, sw hostSwitch, host string, asJSON bool) error {
	client, err := dialVerb()
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	params := map[string]any{"host": host}
	if sw.params != nil {
		params = sw.params(host)
	}
	raw, err := client.Call(sw.verb, params)
	if err != nil {
		return reportVerbError(explainVerbError(sw.verb, err), asJSON)
	}
	if asJSON {
		_, err := fmt.Fprintln(w, string(raw))
		return err
	}
	_, err = fmt.Fprintln(w, sw.done(host))
	return err
}
