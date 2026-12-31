package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/tutor"
)

const groupGettingStarted = "getting-started"

func newTutorCommand() *cobra.Command {
	var list, reset, ascii, keys bool
	cmd := &cobra.Command{
		Use:           "tutor [track]",
		Aliases:       []string{"learn"},
		GroupID:       groupGettingStarted,
		Short:         "Learn tuios in a few minutes, by doing it",
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(_ *cobra.Command, args []string) error {
			switch {
			case list:
				return tutor.List(os.Stdout)
			case reset:
				if err := tutor.Reset(); err != nil {
					return err
				}
				fmt.Println("Tutor progress cleared.")
				return nil
			}
			opts := tutor.Options{ASCII: ascii, Keys: keys}
			if len(args) == 1 {
				opts.Track = args[0]
			}
			return tutor.Run(opts)
		},
	}
	cmd.Flags().BoolVar(&list, "list", false, "List the tracks and exit")
	cmd.Flags().BoolVar(&reset, "reset", false, "Clear your tutor progress and exit")
	cmd.Flags().BoolVar(&ascii, "ascii-only", false, "Draw the tutor with ASCII characters only")
	cmd.Flags().BoolVar(&keys, "has-keys", false, "Every key already goes to the tutor")
	_ = cmd.Flags().MarkHidden("has-keys")
	return cmd
}
