package main

import (
	"github.com/spf13/cobra"
	"tuios.dev/ui/cli"
)

func newTMLEditCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "edit [FILE]",
		Short: "Build an app by dragging parts onto a page",
		Long: `Build an app by dragging parts onto a page. It works in any terminal, in a
tuios pane, and over SSH. You can do each step with the mouse or with keys.

The app is a TML file. The editor saves each change. With no FILE, or a FILE
that does not exist, the editor asks what you want to make. It then makes a
new file and never replaces an old one.

The editor never runs the commands of a file. Run your app with tuios tml run.`,
		Example: `  tuios tml edit
  tuios tml edit my-shop.tml
  tuios tml edit --theme day my-shop.tml`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
				return cmd.Help()
			}
			io := cli.Std()
			io.Out, io.Err = cmd.OutOrStdout(), cmd.ErrOrStderr()
			if code := cli.Main("tuios tml", append([]string{"edit"}, args...), io); code != 0 {
				return &statusError{code: code}
			}
			return nil
		},
	}
}
