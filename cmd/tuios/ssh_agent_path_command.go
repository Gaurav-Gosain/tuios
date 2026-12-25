package main

import (
	"fmt"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/spf13/cobra"
)

func newSSHAgentPathCmd() *cobra.Command {
	var (
		sessionName string
		jsonOut     bool
	)
	cmd := &cobra.Command{
		Use:   "ssh-agent-path",
		Short: "Print the ssh agent link of a session",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			name := paneSessionOr(sessionName)
			if name == "" {
				return errfmt.Errorf("name the session with -s. Outside a pane there is no session to use")
			}
			return runSSHAgentPath(name, jsonOut)
		},
	}
	addSessionFlag(cmd, &sessionName, "Session whose link to print (default: the pane's session)")
	addJSONFlag(cmd, &jsonOut, "Output as JSON, with the socket the link points at")
	return cmd
}

func runSSHAgentPath(name string, jsonOut bool) error {
	var res struct {
		Session string `json:"session"`
		Path    string `json:"path"`
		Follow  bool   `json:"follow"`
		Target  string `json:"target,omitempty"`
	}
	if err := localVerbInto("ssh-agent-path", map[string]any{"session": name}, 0, false, &res); err != nil {
		return err
	}
	if jsonOut {
		return printJSON(res)
	}
	if !res.Follow {
		return &diagnosticError{
			What:  "The daemon does not keep an ssh agent link.",
			Cause: `ssh_agent is not "follow" in [daemon].`,
			Fix:   `set ssh_agent = "follow" in [daemon] of config.toml.`,
		}
	}
	fmt.Println(res.Path)
	return nil
}
