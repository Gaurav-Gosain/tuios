package main

import (
	"github.com/spf13/cobra"
	"tuios.dev/ui/cli"
)

func newTMLEditCommand() *cobra.Command {
	c := &cobra.Command{
		Use:                "edit [FILE]",
		Short:              "Build an app by dragging parts onto a page",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
				return cmd.Help()
			}
			io := cli.Std()
			io.Out, io.Err = cmd.OutOrStdout(), cmd.ErrOrStderr()
			io.Builder = newAppBuilder()
			if code := cli.Main("tuios tml", append([]string{"edit"}, args...), io); code != 0 {
				return &statusError{code: code}
			}
			return nil
		},
	}
	c.Flags().String("theme", "", "Use night, day or own for the editor colors")
	c.Flags().String("helper", "", "Choose a helper or use none to hide the request line")
	return c
}
