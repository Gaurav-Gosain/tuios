package main

import (
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/spf13/cobra"
)

func newDetachClientCmd() *cobra.Command {
	var (
		clientID    string
		fromSession string
		allOther    bool
		jsonOut     bool
	)
	cmd := &cobra.Command{
		Use:   "detach-client",
		Short: "Detach clients from their sessions",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if clientID != "" && fromSession != "" {
				return errfmt.Errorf("give --client or --session, not both")
			}
			return runDetachClient(clientID, fromSession, allOther, jsonOut)
		},
	}
	cmd.Flags().StringVar(&clientID, "client", "", "Detach the client with this id, from tuios list-clients")
	addSessionFlag(cmd, &fromSession, "Detach every client of this session")
	cmd.Flags().BoolVarP(&allOther, "all-other", "a", false, "Keep one client and detach every other client of its session")
	addJSONFlag(cmd, &jsonOut)
	return cmd
}

func runDetachClient(clientID, fromSession string, allOther, jsonOut bool) error {
	params := map[string]any{}
	if clientID != "" {
		params["client"] = clientID
	}
	if fromSession != "" {
		params["session"] = fromSession
	}
	if allOther {
		params["all_other"] = true
	}
	var res struct {
		Detached []string `json:"detached"`
	}
	if err := localVerbInto("detach-client", params, 0, false, &res); err != nil {
		return err
	}
	if jsonOut {
		return printJSON(res)
	}
	switch len(res.Detached) {
	case 0:
		fmt.Println("No client was detached.")
	case 1:
		fmt.Printf("Detached client %s.\n", res.Detached[0])
	default:
		fmt.Printf("Detached %d clients: %s.\n", len(res.Detached), strings.Join(res.Detached, ", "))
	}
	return nil
}
