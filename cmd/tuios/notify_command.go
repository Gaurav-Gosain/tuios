package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/pushnotify"
	"github.com/spf13/cobra"
)

func newNotifyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "notify",
		Short: "Push notifications for the Inbox",
	}
	var jsonOutput bool
	test := &cobra.Command{
		Use:   "test",
		Short: "Send a test notification through each provider",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runNotifyTest(cmd.Context(), cmd.OutOrStdout(), jsonOutput)
		},
	}
	addJSONFlag(test, &jsonOutput, "Output the result per provider as JSON")
	cmd.AddCommand(test, newNotifyPushCommand())
	return cmd
}

type notifyTestResult struct {
	Provider string `json:"provider"`
	Host     string `json:"host,omitempty"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
}

var errNotifyTestFailed = errors.New("a provider failed. The result for each provider is above")

func runNotifyTest(ctx context.Context, w io.Writer, jsonOutput bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return errfmt.Errorf("cannot read config.toml: %w", err)
	}
	n := &cfg.Notify
	providers := pushnotify.Providers(n)
	if len(providers) == 0 {
		return errors.New("no provider is set. Add [notify.ntfy], [notify.pushover] or [notify.webhook] to config.toml")
	}
	if !n.On() && !jsonOutput {
		_, _ = fmt.Fprintln(w, "Notifications are off (notify.enabled = false). The test sends all the same.")
	}
	client := pushnotify.NewClient(n.AllowHTTPRedirects)
	msg := pushnotify.TestMessage(n.WebURL)
	results := make([]notifyTestResult, 0, len(providers))
	failed := false
	for _, p := range providers {
		r := notifyTestResult{Provider: p.Name, Host: p.Host, OK: true}
		if err := p.Send(ctx, client, msg); err != nil {
			r.OK, r.Error = false, err.Error()
			failed = true
		}
		results = append(results, r)
	}
	if jsonOutput {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(results); err != nil {
			return err
		}
	} else {
		for i, r := range results {
			if r.OK {
				_, _ = fmt.Fprintf(w, "%s: sent.\n", providers[i].Label())
				continue
			}
			_, _ = fmt.Fprintf(w, "%s: failed. %s.\n", providers[i].Label(), upperFirst(trimStop(r.Error)))
		}
		if msg.Link == "" && n.WebURL != "" {
			_, _ = fmt.Fprintln(w, "notify.web_url is not an http or https address, so the notification has no link.")
		}
	}
	if failed {
		return errNotifyTestFailed
	}
	return nil
}

func upperFirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}

func trimStop(s string) string {
	for len(s) > 0 && s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	return s
}
