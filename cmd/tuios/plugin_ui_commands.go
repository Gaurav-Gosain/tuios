package main

import (
	"github.com/spf13/cobra"
)

func pluginVerb(verb string, params map[string]any) error {
	client, err := dialVerb()
	if err != nil {
		return err
	}
	defer client.Close()
	_, err = client.Call(verb, params)
	return err
}

func newPluginCellCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plugin-cell",
		Short: "Set or clear a dock cell, from a plugin",
	}
	var action, pane string
	set := &cobra.Command{
		Use:   "set ID TEXT",
		Short: "Set the text of a cell",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			return pluginVerb("plugin-cell", map[string]any{"id": args[0], "text": args[1], "action": action, "pane": pane})
		},
	}
	set.Flags().StringVar(&action, "action", "", "The action of the plugin that a click runs")
	set.Flags().StringVar(&pane, "pane", "", "The pane of the plugin that a click opens")
	clear := &cobra.Command{
		Use:   "clear ID",
		Short: "Remove a cell",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return pluginVerb("plugin-cell", map[string]any{"id": args[0], "clear": true})
		},
	}
	cmd.AddCommand(set, clear)
	return cmd
}

func newPluginNotifyCommand() *cobra.Command {
	var level string
	cmd := &cobra.Command{
		Use:   "plugin-notify TEXT",
		Short: "Show the person a notification, from a plugin",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return pluginVerb("plugin-notify", map[string]any{"text": args[0], "level": level})
		},
	}
	cmd.Flags().StringVar(&level, "level", "", "info, warning or error")
	return cmd
}
