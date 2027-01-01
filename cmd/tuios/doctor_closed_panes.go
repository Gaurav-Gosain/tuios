package main

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
	"github.com/spf13/cobra"
)

func newDoctorClosedPanesCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "closed-panes",
		Short: "List programs that still run after their pane closed",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDoctorClosedPanes(cmd.OutOrStdout(), asJSON)
		},
	}
	addJSONFlag(cmd, &asJSON, "Print the list as JSON")
	return cmd
}

func runDoctorClosedPanes(w io.Writer, asJSON bool) error {
	path, err := session.GetSocketPath()
	if err != nil {
		return err
	}
	panescope.Own(path)
	left := panescope.AllLeft()
	if asJSON {
		if left == nil {
			left = []panescope.Left{}
		}
		raw, err := json.MarshalIndent(map[string]any{"closed_panes": left}, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(w, string(raw))
		return err
	}
	if runtime.GOOS != "linux" {
		fmt.Fprintln(w, "tuios can find these programs only on Linux with systemd.")
		return nil
	}
	if len(left) == 0 {
		fmt.Fprintln(w, "No closed pane has programs that still run.")
		return nil
	}
	for _, l := range left {
		fmt.Fprintf(w, "%s: %d programs, %s\n  Programs: %s\n  Why tuios left them: %s\n  Stop them: systemctl --user stop %s\n",
			l.Scope, l.Programs, units.Bytes(int64(l.Memory)), strings.Join(l.Names, ", "), l.Reason, l.Scope)
	}
	return nil
}
