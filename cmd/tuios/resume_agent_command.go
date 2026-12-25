package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

type resumeAgentResult struct {
	WindowID       string   `json:"window_id"`
	Harness        string   `json:"harness"`
	AgentSessionID string   `json:"agent_session_id"`
	Command        string   `json:"command"`
	Warning        string   `json:"warning"`
	Typed          bool     `json:"typed"`
	LeftOut        []string `json:"left_out"`
	WaitsFor       string   `json:"waits_for"`
	Memory         string   `json:"memory"`
}

func runResumeAgent(sessionName, windowTarget string, dryRun, jsonOutput bool) error {
	sessionName, err := localSession("resume-agent", sessionName)
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	client, err := dialVerb()
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	defer func() { _ = client.Close() }()
	params := map[string]any{"session": sessionName, "window": windowTarget}
	if dryRun {
		params["dry_run"] = true
	}
	raw, err := client.Call("resume-agent", params)
	if err != nil {
		if jsonOutput {
			return reportVerbError(err, true)
		}
		return explainVerbError("resume-agent", err)
	}
	if jsonOutput {
		return printVerbResult(raw, true)
	}
	return printResumeAgent(os.Stdout, raw)
}

func printResumeAgent(w io.Writer, raw json.RawMessage) error {
	var res resumeAgentResult
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	switch {
	case res.WaitsFor == "memory":
		fmt.Fprintf(w, "%s The resume of %s waits until memory is free. You do not need to run this again.\n", plainLine(res.Memory), shortWindowID(res.WindowID))
	case res.WaitsFor != "":
		fmt.Fprintf(w, "The resume of %s waits for the one before it. You do not need to run this again.\n", shortWindowID(res.WindowID))
	case !res.Typed:
		fmt.Fprintln(w, res.Command)
	case res.AgentSessionID == "":
		fmt.Fprintf(w, "Resumed the program in %s: %s\n", shortWindowID(res.WindowID), res.Command)
	default:
		what := "conversation " + plainLine(res.AgentSessionID)
		if h := plainLine(res.Harness); h != "" {
			what = h + " " + what
		}
		fmt.Fprintf(w, "Resumed the %s in %s: %s\n", what, shortWindowID(res.WindowID), res.Command)
	}
	if res.Warning != "" {
		fmt.Fprintln(w, plainLine(res.Warning))
	}
	if len(res.LeftOut) > 0 {
		fmt.Fprintf(w, "tuios omits %s.\n", plainLine(strings.Join(res.LeftOut, ", ")))
	}
	return nil
}

func newResumeAgentCommand() *cobra.Command {
	var sessionName, windowTarget string
	var dryRun, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "resume-agent",
		Short: "Resume the agent conversation or the program that a pane ran before it ended",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runResumeAgent(sessionName, windowTarget, dryRun, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &windowTarget)
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print the command without typing it")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}
