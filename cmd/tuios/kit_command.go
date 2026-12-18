package main

import (
	"github.com/spf13/cobra"
	"tuios.dev/ui/cli"
)

func newKitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "kit COMMAND [FLAGS] [ARGS]",
		Short: "Ask questions and show data from a shell script",
		Long: `Ask questions and show data in a terminal, from a shell script: confirm,
choose, table, spin and chart. The answer goes to standard output. It works in
any terminal, in a tuios pane, and over SSH. Run tuios kit --help for the
commands.`,
		DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, args []string) error {
			if code := cli.Main("tuios kit", args, cli.Std()); code != 0 {
				return &statusError{code: code}
			}
			return nil
		},
	}
}
