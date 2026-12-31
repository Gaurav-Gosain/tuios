package main

import (
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/spf13/cobra"
)

func newCloseWindowCommand() *cobra.Command {
	var sessionName string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "close-window <window>",
		Short: "Close one pane",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runCloseWindow(sessionName, args[0], jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runCloseWindow(sessionName, window string, jsonOutput bool) error {
	sessionName = paneSessionOr(sessionName)
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	if t.window == "" {
		return errfmt.Errorf("name the pane to close")
	}
	stop := t.waitNotice(os.Stderr, jsonOutput)
	raw, err := t.client.Call("close-window", t.params(map[string]any{"window": nil}))
	stop()
	if err != nil {
		return reportVerbError(t.explain("close-window", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	fmt.Printf("Closed %s.\n", window)
	return nil
}
