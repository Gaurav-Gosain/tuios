package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/timemarks"
)

func newTimeMarksCommand() *cobra.Command {
	var sessionName, window string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "time-marks",
		Short: "Show when the commands and agent turns of a pane ran",
		Long: `Show when the commands and agent turns of a pane ran.

A shell with shell integration (OSC 133) marks each command. The daemon records
the time of each mark. An agent hook marks the start and the end of each agent
turn. Each line shows the time, the duration and the exit code.

The same times show at the right edge of each pane when the time marks are on.
To turn them on and off, press leader t m.

Without -w, tuios reads the focused pane.`,
		Example: `  # Show the times of the focused pane
  tuios time-marks

  # Show the times of the pane named build as JSON
  tuios time-marks -w build --json`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runTimeMarks(sessionName, window, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "Target window by name or ID (default: the focused pane)")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runTimeMarks(sessionName, window string, jsonOutput bool) error {
	sessionName = paneSessionOr(sessionName)
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	raw, err := t.client.Call("time-marks", t.params(map[string]any{"window": nil}))
	if err != nil {
		return reportVerbError(t.explain("time-marks", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var out struct {
		Marks []timemarks.Mark `json:"marks"`
	}
	if err := jsonx.Unmarshal(raw, &out); err != nil {
		return err
	}
	labels := timemarks.Labels(out.Marks, 0)
	if len(labels) == 0 {
		fmt.Println("No time marks. Turn on shell integration, or run an agent with hooks.")
		return nil
	}
	for _, l := range labels {
		fmt.Printf("%-6d %s\n", l.Row, l.Text)
	}
	return nil
}
