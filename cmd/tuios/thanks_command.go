package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

const thanksText = `tuios is free and built in the open.
Support it: https://ko-fi.com/gauravgosain
`

func newThanksCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "thanks",
		Short: "Show how to support tuios",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), thanksText)
			return err
		},
	}
}
