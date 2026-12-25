package main

import (
	"github.com/spf13/cobra"
	"tuios.dev/ui/cli"
)

func newTMLRunCommand() *cobra.Command {
	return &cobra.Command{
		Use:                "run FILE",
		Short:              "Run a TML file as an app in this terminal",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
				return cmd.Help()
			}
			io := cli.Std()
			io.Out, io.Err = cmd.OutOrStdout(), cmd.ErrOrStderr()
			if code := cli.Main("tuios tml", append([]string{"run"}, args...), io); code != 0 {
				return &statusError{code: code}
			}
			return nil
		},
	}
}
