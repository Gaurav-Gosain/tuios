package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

func newSwitchSessionCmd() *cobra.Command {
	var (
		fromSession string
		clientID    string
		window      string
		create      bool
		cwd         string
		jsonOut     bool
	)
	cmd := &cobra.Command{
		Use:   "switch-session [HOST:]NAME",
		Short: "Switch an attached client to another session",
		Long: `Switch an attached client to another session in place, the way
go-to does. Nothing is nested.

The client to switch is:
  - the client given with --client, from tuios list-clients
  - else the client that shows the session given with -s
  - else, from a pane, the client that shows the pane's session
  - else the only client attached

HOST is a machine from the [hosts] table. Without HOST the session is on
this machine.

With --create a missing session is created first. --cwd sets the
directory its windows start in. -w also goes to one pane of the session.

When the client shows a session of another machine, a command that runs on
that machine only asks. The client shows a question and stays where it is
until you say yes. The client finds HOST in its own [hosts] table, and
local is the machine that the client runs on.`,
		Example: `  # From a pane: show the session api
  tuios switch-session api

  # Show api, and create it in ~/dev/api if it is missing
  tuios switch-session --create --cwd ~/dev/api api

  # Show the session api on the machine named build
  tuios switch-session build:api

  # Show the pane logs of the session api on build
  tuios switch-session -w logs build:api

  # From outside tuios: switch the client that shows work
  tuios switch-session -s work api`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSessionNames,
		RunE: func(_ *cobra.Command, args []string) error {
			if cwd != "" && !create {
				return errfmt.Errorf("--cwd sets the directory of a session --create makes. Add --create")
			}
			if window != "" && create {
				return errfmt.Errorf("-w names a pane of a session that exists. Remove --create")
			}
			target := federation.ParseSessionTarget(args[0])
			if target.Session == "" {
				return errfmt.Errorf("name the session to switch to")
			}
			host := switchTargetHost(target)
			if cwd != "" && (host == "" || host == federation.LocalHostName) {
				abs, err := checkSessionDir(cwd)
				if err != nil {
					return err
				}
				cwd = abs
			}
			return runSwitchSession(target.Session, host, window, fromSession, clientID, create, cwd, jsonOut)
		},
	}
	addSessionFlag(cmd, &fromSession, "Switch the client that shows this session")
	cmd.Flags().StringVar(&clientID, "client", "", "Switch the client with this id, from tuios list-clients")
	cmd.Flags().StringVarP(&window, "window", "w", "", "Also go to this pane of the session, by its ID or name")
	cmd.Flags().BoolVarP(&create, "create", "c", false, "Create the session if it does not exist")
	cmd.Flags().StringVar(&cwd, "cwd", "", "With --create, the directory the new session's windows start in")
	addJSONFlag(cmd, &jsonOut)
	return cmd
}

func switchTargetHost(t federation.Target) string {
	if !t.Qualified {
		return ""
	}
	return t.Host
}

func runSwitchSession(name, host, window, fromSession, clientID string, create bool, cwd string, jsonOut bool) error {
	params := map[string]any{"name": name}
	if host != "" {
		params["host"] = host
	}
	if window != "" {
		params["window"] = window
	}
	if create {
		params["create"] = true
	}
	if cwd != "" {
		params["cwd"] = cwd
	}
	if fromSession != "" {
		params["session"] = fromSession
	}
	if clientID != "" {
		params["client"] = clientID
	}
	raw, err := localVerb("switch-session", params, 0, false)
	if err != nil {
		return err
	}
	if jsonOut {
		var pretty any
		if err := jsonx.Unmarshal(raw, &pretty); err != nil {
			return errfmt.Errorf("failed to parse response: %w", err)
		}
		out, err := json.MarshalIndent(pretty, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}
	var res struct {
		Session string `json:"session"`
		Host    string `json:"host"`
		Created bool   `json:"created"`
		Already bool   `json:"already"`
		Asked   bool   `json:"asked"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	where := res.Session
	if res.Host != "" {
		where = res.Session + " on " + res.Host
	}
	switch {
	case res.Asked:
		fmt.Printf("The client asks if you want to go to session %s. Answer on its screen.\n", where)
	case res.Already:
		fmt.Printf("The client already shows session %s.\n", where)
	case res.Created:
		fmt.Printf("Created session %s and switched to it.\n", where)
	default:
		fmt.Printf("Switched to session %s.\n", where)
	}
	return nil
}

func checkSessionDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", errfmt.Errorf("--cwd %s: %w", dir, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", errfmt.Errorf("--cwd %s: the directory does not exist", dir)
	}
	if !info.IsDir() {
		return "", errfmt.Errorf("--cwd %s: this is not a directory", dir)
	}
	return abs, nil
}
