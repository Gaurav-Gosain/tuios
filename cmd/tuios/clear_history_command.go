package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newClearHistoryCommand() *cobra.Command {
	var sessionName, window string
	var screen, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "clear-history",
		Short: "Clear the scrollback of a pane",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runClearHistory(sessionName, window, screen, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "Target window by name or ID (default: the focused pane)")
	cmd.Flags().BoolVar(&screen, "screen", false, "Also remove the rows above the prompt")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runClearHistory(sessionName, window string, screen, jsonOutput bool) error {
	sessionName = paneSessionOr(sessionName)
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	raw, err := t.client.Call("clear-history", t.params(map[string]any{"window": nil, "screen": screen}))
	if err != nil {
		return reportVerbError(t.explain("clear-history", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	fmt.Println("Cleared the scrollback.")
	return nil
}
