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
	NewPane        bool     `json:"new_pane"`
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
	in := "in "
	if res.NewPane {
		in = "in a new pane, "
	}
	switch {
	case res.WaitsFor == "memory":
		fmt.Fprintf(w, "%s The resume of %s waits until memory is free. You do not need to run this again.\n", plainLine(res.Memory), shortWindowID(res.WindowID))
	case res.WaitsFor != "":
		fmt.Fprintf(w, "The resume of %s waits for the one before it. You do not need to run this again.\n", shortWindowID(res.WindowID))
	case !res.Typed:
		fmt.Fprintln(w, res.Command)
	case res.AgentSessionID == "":
		fmt.Fprintf(w, "Resumed the program %s%s: %s\n", in, shortWindowID(res.WindowID), res.Command)
	default:
		what := "conversation " + plainLine(res.AgentSessionID)
		if h := plainLine(res.Harness); h != "" {
			what = h + " " + what
		}
		fmt.Fprintf(w, "Resumed the %s %s%s: %s\n", what, in, shortWindowID(res.WindowID), res.Command)
	}
	if res.Warning != "" {
		fmt.Fprintln(w, plainLine(res.Warning))
	}
	if len(res.LeftOut) > 0 {
		fmt.Fprintf(w, "tuios omits %s.\n", plainLine(strings.Join(res.LeftOut, ", ")))
	}
	return nil
}

type resumedAgents struct {
	Scope  string `json:"scope"`
	Memory string `json:"memory"`
	Agents []struct {
		resumeAgentResult
		Session string `json:"session"`
		Name    string `json:"name"`
		Error   string `json:"error"`
	} `json:"agents"`
}

func runResumeAll(sessionName string, dryRun, jsonOutput bool) error {
	sessionName, err := localSession("resume-agent", sessionName)
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	client, err := dialVerb()
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	defer func() { _ = client.Close() }()
	params := map[string]any{"all": true}
	if sessionName != "" {
		params["session"] = sessionName
	}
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
	var res resumedAgents
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if jsonOutput {
		if err := printVerbResult(raw, true); err != nil {
			return err
		}
	} else {
		printResumedAgents(os.Stdout, res, dryRun)
	}
	failed := 0
	for _, a := range res.Agents {
		if a.Error != "" {
			failed++
		}
	}
	switch {
	case failed == 0:
		return nil
	case jsonOutput:
		os.Exit(1)
	}
	return errfmt.Errorf("%d of %d agents did not resume", failed, len(res.Agents))
}

func printResumedAgents(w io.Writer, res resumedAgents, dryRun bool) {
	if len(res.Agents) == 0 {
		switch res.Scope {
		case "children":
			fmt.Fprintln(w, "None of your agents waits for a resume.")
		case "session":
			fmt.Fprintln(w, "No agent in this session waits for a resume.")
		default:
			fmt.Fprintln(w, "No agent waits for a resume.")
		}
		return
	}
	waits := false
	for _, a := range res.Agents {
		line := plainLine(a.Session) + ": " + plainLine(a.Name) + " "
		switch {
		case a.Error != "":
			line += "is not resumed: " + strings.TrimPrefix(plainLine(a.Error), "resume-agent is refused: ")
		case dryRun:
			line += "resumes with: " + plainLine(a.Command)
		case a.WaitsFor == "memory":
			line += "waits for memory"
		case a.WaitsFor != "":
			line += "waits for its turn"
		case a.NewPane:
			line += "is resumed in a new pane"
		default:
			line += "is resumed"
		}
		if a.Error != "" || !dryRun {
			line = strings.TrimSuffix(line, ".") + "."
		}
		if a.Error == "" && a.Warning != "" {
			line += " " + plainLine(a.Warning) + "."
		}
		if a.Error == "" && len(a.LeftOut) > 0 {
			line += " tuios omits " + plainLine(strings.Join(a.LeftOut, ", ")) + "."
		}
		fmt.Fprintln(w, line)
		waits = waits || a.WaitsFor != ""
	}
	if res.Memory != "" {
		fmt.Fprintln(w, plainLine(res.Memory))
	}
	if waits {
		fmt.Fprintln(w, "The agents that wait resume one after another. You do not need to run this again.")
	}
}

func newResumeAgentCommand() *cobra.Command {
	var sessionName, windowTarget string
	var all, dryRun, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "resume-agent",
		Short: "Resume the agent conversation or the program that a pane ran before it ended",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if all {
				return runResumeAll(sessionName, dryRun, jsonOutput)
			}
			return runResumeAgent(sessionName, windowTarget, dryRun, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &windowTarget)
	cmd.Flags().BoolVar(&all, "all", false, "Resume every agent that waits for a resume in the Inbox, one after another")
	cmd.MarkFlagsMutuallyExclusive("all", "window")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print the command without typing it")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}
