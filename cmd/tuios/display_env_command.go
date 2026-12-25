package main

import (
	"fmt"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/shquote"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/spf13/cobra"
)

func newDisplayEnvCmd() *cobra.Command {
	var (
		sessionName string
		jsonOut     bool
	)
	cmd := &cobra.Command{
		Use:   "display-env",
		Short: "Print the display of a session as export lines",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			name := paneSessionOr(sessionName)
			if name == "" {
				return errfmt.Errorf("name the session with -s. Outside a pane there is no session to use")
			}
			return runDisplayEnv(name, jsonOut)
		},
	}
	addSessionFlag(cmd, &sessionName, "Session whose display to print (default: the pane's session)")
	addJSONFlag(cmd, &jsonOut, "Output as JSON, with the link and the socket it points at")
	return cmd
}

func runDisplayEnv(name string, jsonOut bool) error {
	var res struct {
		Session string            `json:"session"`
		Follow  bool              `json:"follow"`
		Own     bool              `json:"own"`
		Link    string            `json:"link"`
		Target  string            `json:"target,omitempty"`
		Env     map[string]string `json:"env"`
	}
	if err := localVerbInto("display-env", map[string]any{"session": name}, 0, false, &res); err != nil {
		return err
	}
	if jsonOut {
		return printJSON(res)
	}
	kKeys := make([]string, 0, len(res.Env))
	for k := range res.Env {
		kKeys = append(kKeys, k)
	}
	slices.Sort(kKeys)
	for _, k := range kKeys {
		fmt.Printf("export %s=%s\n", k, shquote.Quote(res.Env[k]))
	}
	return nil
}
