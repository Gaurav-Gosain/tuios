package main

import (
	"github.com/spf13/cobra"
	"tuios.dev/ui/cli"
)

func newTMLEditCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "edit [FILE]",
		Short: "Build an app by dragging parts onto a page",
		Long: `Toffee builds an app from parts that you drag onto a page. It works in any
terminal, in a tuios pane, and over SSH. You can do each step with the mouse or with keys.

The app is a TML file. The editor saves each change. With no FILE, or a FILE
that does not exist, the editor asks what you want to make. It then makes a
new file and never replaces an old one.

Make my app writes a program that starts without tuios, beside the TML file. The
editor starts it to check that it works. It can also write a copy for a friend
who uses Windows, a Mac or Linux. The first time, it downloads one file from the
tuios release and checks its checksum.

The line at the bottom takes a request in your own words. It uses Claude Code,
Codex or Antigravity, when one of them is on this computer. You see the change
first. Use --helper to choose one, or --helper none to hide the line.

Building and Try it never run the commands of a file. The finished app asks you
before it runs a command.`,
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
			io.Builder = newAppBuilder()
			if code := cli.Main("tuios tml", append([]string{"edit"}, args...), io); code != 0 {
				return &statusError{code: code}
			}
			return nil
		},
	}
}
