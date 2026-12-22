package main

import (
	"fmt"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/quota"
	"github.com/spf13/cobra"
)

func newQuotaCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "quota",
		Short: "Show how much quota active agents have used on this machine",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, err := dialSessionTarget("")
			if err != nil {
				return err
			}
			defer t.Close()
			raw, err := t.client.CallWithTimeout("pane-usage", map[string]any{"quota": true}, quota.CallTimeout)
			if err != nil {
				return reportVerbError(err, asJSON)
			}
			var res struct {
				Quota []quota.Reading `json:"quota"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return err
			}
			if asJSON {
				data, err := jsonx.Marshal(res)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
				return err
			}
			if len(res.Quota) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No Claude Code, Codex or Antigravity agent runs in tuios on this machine.")
			}
			for _, r := range res.Quota {
				fmt.Fprintln(cmd.OutOrStdout(), r.Text(time.Now()))
			}
			return nil
		},
	}
	addJSONFlag(cmd, &asJSON)
	return cmd
}
