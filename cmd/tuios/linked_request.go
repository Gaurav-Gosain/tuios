package main

import (
	"errors"

	"github.com/spf13/cobra"
)

func addRequestID(cmd *cobra.Command, id *string) {
	cmd.Flags().StringVar(id, "request-id", "", "For a linked machine, repeat this unique ID only to retry the same message (up to 80 bytes)")
}

func checkRequestID(id, session, window string) error {
	if id == "" {
		return nil
	}
	if len(id) > 80 {
		return errors.New("use a request ID of at most 80 bytes")
	}
	host, _, _, err := resolveTarget(session, window)
	if err != nil {
		return err
	}
	if host == "" {
		return errors.New("use --request-id with a linked machine")
	}
	return nil
}
