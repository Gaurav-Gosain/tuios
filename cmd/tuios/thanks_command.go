package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

// thanksText is all that tuios thanks prints. It is a constant, so the command
// needs no daemon, no config and no network.
const thanksText = `tuios is free and built in the open.
Support it: https://ko-fi.com/gauravgosain
`

func newThanksCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "thanks",
		Short: "Show how to support tuios",
		Long: `Show how to support tuios: two lines with the link to its Ko-fi page.

The command needs no daemon, no flags and no network.`,
		Example: `  tuios thanks`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), thanksText)
			return err
		},
	}
}
