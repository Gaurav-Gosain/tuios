package main

import (
	"fmt"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

func newPiPCommand() *cobra.Command {
	var session string
	var off, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "pip [window]",
		Short: "Pin a pane as the picture-in-picture view",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			window := ""
			if len(args) > 0 {
				window = args[0]
			}
			if off && window != "" {
				return errfmt.Errorf("--off unpins whatever is pinned, so it takes no window")
			}
			return runPiP(session, window, off, jsonOutput)
		},
	}
	addSessionFlag(cmd, &session)
	cmd.Flags().BoolVar(&off, "off", false, "Unpin whatever is pinned")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runPiP(sessionName, window string, off, jsonOutput bool) error {

	params := map[string]any{"session": sessionName}
	if window != "" {
		params["window"] = window
	}
	if off {
		params["off"] = true
	}
	raw, err := localVerb("pip", params, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(raw, jsonOutput)
	}
	var res struct {
		Pinned   bool   `json:"pinned"`
		WindowID string `json:"window_id"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if !res.Pinned {
		fmt.Println("No pane is pinned.")
		return nil
	}
	fmt.Printf("Pinned %s.\n", shortWindowID(res.WindowID))
	return nil
}
