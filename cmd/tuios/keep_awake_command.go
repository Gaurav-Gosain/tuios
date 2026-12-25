package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

type keepAwakeStatus struct {
	Mode      string `json:"mode"`
	Held      bool   `json:"held"`
	Working   int    `json:"working"`
	Busy      int    `json:"busy"`
	Power     string `json:"power,omitempty"`
	Since     string `json:"since,omitempty"`
	Method    string `json:"method"`
	Error     string `json:"error,omitempty"`
	Saved     *bool  `json:"saved,omitempty"`
	SaveError string `json:"save_error,omitempty"`
}

func newKeepAwakeCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:       "keep-awake [status|off|busy|agents|on]",
		Aliases:   []string{"awake"},
		Short:     "Keep the machine awake while panes are busy",
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: append([]string{"status"}, config.KeepAwakeModes...),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && args[0] == "status" {
				args = nil
			}
			if len(args) == 1 && !slices.Contains(config.KeepAwakeModes, args[0]) {
				return errfmt.Errorf("%q is not a mode. Use status, off, busy, agents or on", args[0])
			}
			return runKeepAwake(cmd.OutOrStdout(), args, jsonOut)
		},
	}
	addJSONFlag(cmd, &jsonOut)
	return cmd
}

func runKeepAwake(w io.Writer, args []string, jsonOut bool) error {
	verb, params := "get-keep-awake", map[string]any{}
	if len(args) == 1 {
		verb, params = "set-keep-awake", map[string]any{"mode": args[0]}
	}
	var st keepAwakeStatus
	if err := localVerbInto(verb, params, 0, false, &st); err != nil {
		return err
	}
	if jsonOut {
		return printJSON(st)
	}
	writeKeepAwake(w, st)
	if st.SaveError != "" {
		fmt.Fprintf(os.Stderr, "Warning: config.toml was not written: %s. The mode applies until the daemon stops.\n", st.SaveError)
	}
	return nil
}

func writeKeepAwake(w io.Writer, st keepAwakeStatus) {
	fmt.Fprintf(w, "Mode:     %s\n", st.Mode)
	agents := fmt.Sprintf("%d agents work", st.Working)
	if st.Working == 1 {
		agents = "1 agent works"
	}
	switch {
	case st.Error != "":
		fmt.Fprintf(w, "Hold:     none. The machine cannot be kept awake: %s\n", st.Error)
	case st.Held:
		fmt.Fprintf(w, "Hold:     the machine stays awake (%s)\n", st.Method)
	default:
		fmt.Fprintln(w, "Hold:     none. The machine can sleep")
	}
	fmt.Fprintf(w, "Agents:   %s on this machine\n", agents)
	if st.Mode == config.KeepAwakeBusy {
		panes := fmt.Sprintf("%d panes are busy", st.Busy)
		if st.Busy == 1 {
			panes = "1 pane is busy"
		}
		fmt.Fprintf(w, "Panes:    %s on this machine\n", panes)
	}
	switch st.Power {
	case "ac":
		fmt.Fprintln(w, "Power:    adapter")
	case "battery":
		fmt.Fprintln(w, "Power:    battery. A closed lid still puts a Mac to sleep")
	}
}

func newDoctorKeepAwakeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "keep-awake",
		Short: "Check that tuios can keep this machine awake",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDoctorKeepAwake(cmd.OutOrStdout())
		},
	}
}

func runDoctorKeepAwake(w io.Writer) error {
	method, ok, detail := keepAwakeMethodCheck()
	if ok {
		fmt.Fprintf(w, "Method:   %s, ready\n", method)
	} else {
		fmt.Fprintf(w, "Method:   %s, not ready: %s\n", method, detail)
	}
	if running, err := session.DaemonAvailable(); err != nil {
		return err
	} else if !running {
		fmt.Fprintln(w, "Daemon:   not running. Start tuios to see the hold")
		return nil
	}
	var st keepAwakeStatus
	if err := localVerbInto("get-keep-awake", map[string]any{}, 0, false, &st); err != nil {
		return err
	}
	writeKeepAwake(w, st)
	if st.Mode == config.KeepAwakeOff {
		fmt.Fprintln(w, "Turn it on with 'tuios keep-awake busy'.")
	}
	return nil
}
