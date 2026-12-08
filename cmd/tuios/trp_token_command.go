package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

type trpTokenResult struct {
	Token     string   `json:"token"`
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Grants    []string `json:"grants"`
	Streams   []string `json:"streams"`
	Session   string   `json:"session"`
	Panes     []string `json:"panes"`
	Ports     []int    `json:"ports"`
	Expires   string   `json:"expires"`
	Running   bool     `json:"running"`
	Pin       string   `json:"pin"`
	Port      int      `json:"port"`
	Scopes    []string `json:"scopes"`
	SessionID string   `json:"session_id"`
}

func newServerTokenCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "token",
		Short: "Make, list and revoke agent tokens for TRP (experimental)",
		Long: `An agent token lets an agent or a script on another machine use the TRP
server of this machine with no SSH key of the user. It gets only what the
token names, until the token expires or you revoke it.

A token names pane grants and TRP streams:

  grants   read, write, mail, fan, respond, files, task, admin, as for a
           pane (see 'tuios pane-grants'). The daemon holds every verb and
           event of the token to them. --session binds them to one session,
           which every grant but admin needs, and --pane limits typing to
           some panes of it.
  streams  attach (a full client), transfer (tuios cp over TRP) and forward
           (a port forward). attach and transfer reach past the grants, so
           they need admin. --port limits forward to some ports. Without
           --port, forward reaches every port of the loopback of this
           machine, so it needs admin too.

A token that names nothing grants nothing, so it is refused. The token is
shown once, when it is made. The daemon keeps only its SHA-256.`,
	}
	cmd.AddCommand(newServerTokenCreateCommand(), newServerTokenListCommand(), newServerTokenRevokeCommand())
	return cmd
}

func newServerTokenCreateCommand() *cobra.Command {
	var label, sessionName, expires string
	var grants, streams, panes []string
	var ports []int
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Make an agent token",
		Example: `  # Read one session for 8 hours
  tuios server token create --label ci --grants read --session work --expires 8h

  # Read the session and type into one pane of it
  tuios server token create --grants read,write --session work --pane build

  # Reach only the web server on port 8080, with no pane grant
  tuios server token create --label preview --stream forward --port 8080

  # Everything an SSH key gets, but no port forwards, for one day
  tuios server token create --grants admin --stream attach,transfer --expires 1d`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			params := map[string]any{"grants": grants, "streams": streams, "expires": expires}
			if label != "" {
				params["label"] = label
			}
			if sessionName != "" {
				params["session"] = sessionName
			}
			if len(panes) > 0 {
				params["panes"] = panes
			}
			if len(ports) > 0 {
				params["ports"] = ports
			}
			raw, err := localVerb("trp-token-create", params, 0, jsonOutput)
			if err != nil {
				return err
			}
			if jsonOutput {
				return printVerbResult(raw, true)
			}
			var res trpTokenResult
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return errfmt.Errorf("failed to parse response: %w", err)
			}
			fmt.Println("Agent token, shown only this time. Keep it secret:")
			fmt.Println(res.Token)
			fmt.Println()
			fmt.Print(describeToken(res))
			if res.Running {
				fmt.Printf("TRP server pin: %s, port %d\n", res.Pin, res.Port)
			} else {
				fmt.Println("No TRP server runs on this machine. Start one with 'tuios server --listen :PORT'.")
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&label, "label", "", "A name for the token")
	f.StringSliceVar(&grants, "grants", nil, "Pane grants, comma separated: read, write, mail, fan, respond, files, task, admin")
	f.StringSliceVar(&streams, "stream", nil, "TRP streams, comma separated: attach, transfer, forward")
	f.StringVarP(&sessionName, "session", "s", "", "Bind the grants to this session")
	f.StringSliceVar(&panes, "pane", nil, "Type only into these panes of the session, by name or id")
	f.IntSliceVar(&ports, "port", nil, "With --stream forward: forward only to these ports, comma separated (default: every port, which needs admin)")
	f.StringVar(&expires, "expires", "1h", "How long the token works: 30m, 8h or 7d, at most 30 days")
	addJSONFlag(cmd, &jsonOutput)
	_ = cmd.RegisterFlagCompletionFunc("grants", completeGrantNames)
	_ = cmd.RegisterFlagCompletionFunc("stream", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return trptoken.StreamNames, cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}

func describeToken(t trpTokenResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Id:      %s\n", t.ID)
	fmt.Fprintf(&b, "Label:   %s\n", plainLine(t.Label))
	fmt.Fprintf(&b, "Grants:  %s\n", grantList(t.Grants))
	fmt.Fprintf(&b, "Streams: %s\n", tokenList(t.Streams))
	if t.Session != "" {
		fmt.Fprintf(&b, "Session: %s\n", plainLine(t.Session))
	}
	if len(t.Panes) > 0 {
		fmt.Fprintf(&b, "Panes:   %s\n", tokenList(shortIDs(t.Panes)))
	}
	if slices.Contains(t.Streams, trptoken.StreamForward) {
		fmt.Fprintf(&b, "Ports:   %s\n", portList(t.Ports))
	}
	fmt.Fprintf(&b, "Expires: %s\n", localTime(t.Expires))
	return b.String()
}

func tokenList(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	clean := make([]string, len(names))
	for i, n := range names {
		clean[i] = plainLine(n)
	}
	return strings.Join(clean, ", ")
}

func portList(ports []int) string {
	if len(ports) == 0 {
		return "all"
	}
	out := make([]string, len(ports))
	for i, p := range ports {
		out[i] = strconv.Itoa(p)
	}
	return strings.Join(out, ", ")
}

func tokenPorts(t trpTokenResult) string {
	if !slices.Contains(t.Streams, trptoken.StreamForward) {
		return "none"
	}
	return portList(t.Ports)
}

func shortIDs(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = shortWindowID(id)
	}
	return out
}

func localTime(rfc string) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return plainLine(rfc)
	}
	return t.Local().Format("2006-01-02 15:04 MST")
}

func newServerTokenListCommand() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the agent tokens that have not expired",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, err := localVerb("trp-token-list", nil, 0, jsonOutput)
			if err != nil {
				return err
			}
			if jsonOutput {
				return printVerbResult(raw, true)
			}
			var res struct {
				Tokens []trpTokenResult `json:"tokens"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return errfmt.Errorf("failed to parse response: %w", err)
			}
			if len(res.Tokens) == 0 {
				fmt.Println("No agent tokens.")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tLABEL\tGRANTS\tSTREAMS\tPORTS\tSESSION\tPANES\tEXPIRES")
			for _, t := range res.Tokens {
				sess := t.Session
				if sess == "" {
					sess = "any"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, plainLine(t.Label), tokenList(t.Grants), tokenList(t.Streams),
					tokenPorts(t), plainLine(sess), tokenList(shortIDs(t.Panes)), localTime(t.Expires))
			}
			return w.Flush()
		},
	}
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func newServerTokenRevokeCommand() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "revoke ID",
		Short: "Revoke an agent token and close its connections",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, err := localVerb("trp-token-revoke", map[string]any{"id": args[0]}, 0, jsonOutput)
			if err != nil {
				return err
			}
			if jsonOutput {
				return printVerbResult(raw, true)
			}
			fmt.Printf("Revoked the agent token %s.\n", plainLine(args[0]))
			return nil
		},
	}
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}
