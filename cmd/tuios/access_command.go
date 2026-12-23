package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

func newRequestAccessCommand() *cobra.Command {
	var reason string
	var timeout int
	var noWait, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "request-access <access> --reason <text>",
		Short: "Ask the person for access that this pane does not have",
		Long: `Ask the person for access that this pane does not have. An agent runs it in its
own pane, after tuios refused a command.

  read     read other panes
  write    type in other panes
  mail     send messages to agents in every session
  fan      start more agents
  respond  answer questions for the person in other panes
  files    copy files between machines
  task     change task cards
  startup  answer the startup questions of the agents that this pane started
  tools    approve commands of the agents that this pane started

The person sees who asks, the reason and what the access means. They answer in
tuios: no, for this task until the agent ends, or always.

A pane that an agent started cannot ask for more than that agent has. No pane
can ask for admin. One request for each access is open at a time. A No holds
until the person removes it in Settings, Daemon, Access.

It exits 0 when the person allows it, and 1 when they refuse. When --timeout
runs out first, it exits 2 and the request stays open. The answer is then sent
to the pane as a message.`,
		Example: `  # Ask, and wait for the answer
  tuios request-access write --reason 'Restart the dev server in pane web'

  # Ask and go on
  tuios request-access startup --reason 'I start three workers' --no-wait`,
		Args:      cobra.ExactArgs(1),
		ValidArgs: session.AccessNames,
		RunE: func(_ *cobra.Command, args []string) error {
			params := map[string]any{"access": args[0], "reason": reason, "wait": !noWait}
			wait := session.MaxAskWait
			if timeout > 0 {
				params["timeout"] = timeout
				wait = time.Duration(timeout) * time.Millisecond
			}
			client, err := dialVerb()
			if err != nil {
				return reportVerbError(err, jsonOutput)
			}
			defer func() { _ = client.Close() }()
			raw, err := client.CallWithTimeout("request-access", params, wait+15*time.Second)
			if err != nil {
				if jsonOutput {
					return reportVerbError(err, true)
				}
				return explainVerbError("request-access", err)
			}
			if jsonOutput {
				return printVerbResult(raw, true)
			}
			return printAccessRequest(os.Stdout, os.Stderr, raw)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "Why you need it, in one line of at most 160 bytes. The person reads it")
	cmd.Flags().IntVar(&timeout, "timeout", 0, "Milliseconds to wait for the answer (default: agents.ask_wait_seconds, at most one hour)")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "Ask and return at once. The answer arrives as a message")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func printAccessRequest(out, errs io.Writer, raw json.RawMessage) error {
	var res struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	switch res.Status {
	case session.AccessAllowed:
		fmt.Fprintln(out, plainLine(res.Note))
		return nil
	case session.AccessOpen:
		fmt.Fprintln(errs, plainLine(res.Note))
		return &statusError{code: askPendingStatus}
	}
	fmt.Fprintln(errs, plainLine(res.Note))
	return &statusError{code: 1}
}

func newAccessCommand() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "access",
		Short: "List what you let agents and other machines do",
		Long: `List the access that you gave to agents and to other machines, what you
refused, and the requests that wait for your answer.

You answer a request in tuios, in the dialog that it opens. No command answers
one. Settings, Daemon, Access shows the same list.

Run this command in a terminal outside tuios. It is refused in every pane.`,
		Example: `  # List it
  tuios access

  # Remove one entry
  tuios access remove 9f86d081884c7d65`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			raw, err := localVerb("list-access", map[string]any{}, 0, jsonOutput)
			if err != nil {
				return err
			}
			if jsonOutput {
				return printVerbResult(raw, true)
			}
			return printAccessList(os.Stdout, raw)
		},
	}
	cmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "Output result as JSON")
	cmd.AddCommand(&cobra.Command{
		Use:   "remove <id>",
		Short: "Remove one entry of the access list",
		Long: `Remove one entry of the access list. Allowed access ends at once. After you
remove a refusal, the agent can ask again.`,
		Example: "  tuios access remove 9f86d081884c7d65",
		Args:    cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, err := localVerb("remove-access", map[string]any{"id": args[0]}, 0, jsonOutput)
			if err != nil {
				return err
			}
			if jsonOutput {
				return printVerbResult(raw, true)
			}
			var res struct {
				Removed session.AccessEntry `json:"removed"`
				Warning string              `json:"warning"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return errfmt.Errorf("failed to parse response: %w", err)
			}
			fmt.Printf("Removed. %s: %s.\n", plainLine(res.Removed.Who), plainLine(res.Removed.What))
			printVerbWarning(res.Warning)
			return nil
		},
	})
	return cmd
}

func printAccessList(out io.Writer, raw json.RawMessage) error {
	var res struct {
		Entries []session.AccessEntry `json:"entries"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if len(res.Entries) == 0 {
		fmt.Fprintln(out, "No agent and no other machine has more access than the default.")
		return nil
	}
	for _, e := range res.Entries {
		since := ""
		if e.Since > 0 {
			since = " since " + time.Unix(0, e.Since).Format("2006-01-02 15:04")
		}
		scope := ""
		if e.State == session.AccessAllowed && e.Scope == session.AccessAgent {
			scope = ", until the agent ends"
		}
		name := ""
		if e.Name != "" {
			name = fmt.Sprintf("  name %q", plainLine(e.Name))
		}
		fmt.Fprintf(out, "%s: %s\n  %s%s%s  [%s]%s\n", plainLine(e.Who), plainLine(e.What), e.State, since, scope, plainLine(e.ID), name)
	}
	return nil
}
