package main

import (
	"github.com/spf13/cobra"
	"tuios.dev/ui/cli"
)

func newTMLRunCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "run FILE",
		Short: "Run a TML file as an app in this terminal",
		Long: `Run a TML file as an app on the whole screen of this terminal. It works in
any terminal, in a tuios pane, and over SSH. A data element fills the state
from a command, and a run action runs a command when the person presses a
button. A close action quits and prints its value as JSON.

The app asks you before it runs a program, reads a file or opens a page for
the first time, and shows what it wants to do. It asks again when that
changes. Use --no-commands to look at a file without running its commands.
Use --allow-commands for a file you trust, to run its commands without a
question. tuios tml show never runs the commands of a file.`,
		Example: `  tuios tml run dashboard.tml
  tuios tml run --no-commands downloaded.tml
  choice=$(tuios tml run pick.tml)`,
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
