package main

import (
	"github.com/spf13/cobra"
	"tuios.dev/ui/cli"
)

func newKitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "kit COMMAND [FLAGS] [ARGS]",
		Short: "Ask questions and show data from a shell script",
		Long: `Ask questions and show data in a terminal, from a shell script. The answer
goes to standard output. It works in any terminal, in a tuios pane, and over SSH.

Commands:
  confirm   Ask a yes or no question
  choose    Pick one or more lines from a list
  filter    Type to find a line, then choose it
  input     Ask for one line of text
  write     Ask for text on several lines
  table     Show CSV, TSV or JSON as a table
  spin      Run a command and show a spinner
  chart     Draw numbers as a chart
  run       Run a TML file as an app

The exit status is 0 for yes or an answer, 1 for no, 2 for a bad command line
and 130 for esc or ctrl+c. Run tuios kit COMMAND --help for the flags of a
command.`,
		Example: `  tuios kit confirm "Deploy to production?" && ./deploy.sh
  branch=$(git branch --format='%(refname:short)' | tuios kit choose)
  tuios kit spin --title "Running tests" -- go test ./...
  kubectl top pods | tuios kit table
  seq 1 20 | tuios kit chart --kind spark`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
				return cmd.Help()
			}
			io := cli.Std()
			io.Out, io.Err = cmd.OutOrStdout(), cmd.ErrOrStderr()
			if code := cli.Main("tuios kit", args, io); code != 0 {
				return &statusError{code: code}
			}
			return nil
		},
	}
}
