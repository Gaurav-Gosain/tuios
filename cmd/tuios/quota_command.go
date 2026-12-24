package main

import (
	"fmt"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/quota"
	"github.com/spf13/cobra"
)

func newQuotaCommand() *cobra.Command {
	var asJSON bool
	var host string
	cmd := &cobra.Command{
		Use:   "quota",
		Short: "Show usage and reset times for each plan",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !federation.IsHostName(host) {
				return errfmt.Errorf("invalid host name. Use a name from tuios hosts")
			}
			t, err := dialSessionTarget(host + ":")
			if err != nil {
				return err
			}
			defer t.Close()
			raw, err := t.client.CallWithTimeout("pane-usage", map[string]any{"plans": true}, quota.CallTimeout)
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
				fmt.Fprintln(cmd.OutOrStdout(), "No plan reported usage. Check that you are signed in.")
			}
			for _, r := range res.Quota {
				fmt.Fprintln(cmd.OutOrStdout(), r.Text(time.Now()))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&host, "host", "s", federation.LocalHostName, "Read plans on this host")
	addJSONFlag(cmd, &asJSON)
	return cmd
}
