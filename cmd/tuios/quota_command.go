package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/quota"
	"github.com/spf13/cobra"
)

func newQuotaCommand() *cobra.Command {
	var asJSON, all bool
	var host string
	cmd := &cobra.Command{
		Use:   "quota",
		Short: "Show usage and reset times for each plan",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !federation.IsHostName(host) {
				return errfmt.Errorf("invalid host name. Use a name from tuios hosts")
			}
			hosts, late := []string{host}, map[string]bool{}
			if all {
				raw, err := askHostLinks(nil, hostLinksLimit, asJSON)
				if err != nil {
					return err
				}
				var list struct {
					Hosts []hostReport `json:"hosts"`
				}
				if err := jsonx.Unmarshal(raw, &list); err != nil {
					return err
				}
				for _, h := range list.Hosts {
					if h.Host != federation.LocalHostName && federation.IsHostName(h.Host) {
						hosts = append(hosts, h.Host)
						late[h.Host] = h.connecting()
					}
				}
			}
			var requests []quota.Request
			for _, name := range hosts {
				requests = append(requests, quota.Request{Host: name, Read: func() (json.RawMessage, error) {
					if late[name] {
						return nil, errNoAnswerYet
					}
					t, err := dialSessionTarget(name + ":")
					if err != nil {
						return nil, err
					}
					defer t.Close()
					return t.client.CallWithTimeout("pane-usage", map[string]any{"plans": true}, quota.CallTimeout)
				}})
			}
			res := struct {
				Quota       []quota.Reading `json:"quota"`
				Unavailable []string        `json:"unavailable,omitempty"`
			}{Quota: []quota.Reading{}}
			for i, r := range quota.Fetch(requests) {
				if r.Err != nil {
					if !all {
						return reportVerbError(r.Err, asJSON)
					}
					res.Unavailable = append(res.Unavailable, hosts[i])
					continue
				}
				res.Quota = append(res.Quota, r.Quota...)
			}
			now := time.Now()
			for i, r := range res.Quota {
				res.Quota[i] = r.Current(now)
			}
			if asJSON {
				data, err := jsonx.Marshal(res)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
				return err
			}
			for _, name := range res.Unavailable {
				fmt.Fprintf(cmd.ErrOrStderr(), "Cannot read plans on %s. Check the host connection.\n", name)
			}
			if len(res.Quota) == 0 && len(res.Unavailable) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No plan reported usage. Check that you are signed in.")
			}
			for _, r := range res.Quota {
				fmt.Fprintln(cmd.OutOrStdout(), r.Text(now))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&host, "host", "s", federation.LocalHostName, "Read plans on this host")
	cmd.Flags().BoolVar(&all, "all", false, "Read plans on this machine and all linked hosts")
	cmd.MarkFlagsMutuallyExclusive("all", "host")
	addJSONFlag(cmd, &asJSON)
	return cmd
}
