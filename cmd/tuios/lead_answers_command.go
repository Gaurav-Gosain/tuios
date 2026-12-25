package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

func newSetLeadAnswersCommand() *cobra.Command {
	var sessionName, window string
	var allow []string
	var add, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "set-lead-answers",
		Short: "Let a lead agent answer the prompts of the agents it started",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			switch {
			case len(allow) == 0:
				return errors.New("give --allow: startup, tools, both with a comma, or none")
			case sessionName == "" && window == "":
				return errors.New("name the lead pane with --window, or give --session for each pane you started in it")
			}
			return runSetLeadAnswers(sessionName, window, allow, add, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "The lead pane, by name or id")
	cmd.Flags().StringSliceVar(&allow, "allow", nil, "What the lead may answer, comma separated: startup, tools, or none")
	cmd.Flags().BoolVar(&add, "add", false, "Keep what the lead may answer already, and add to it")
	addJSONFlag(cmd, &jsonOutput)
	_ = cmd.RegisterFlagCompletionFunc("allow", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return append(append([]string{}, session.LeadAnswerNames...), "none"), cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}

func runSetLeadAnswers(sessionName, window string, allow []string, add, jsonOutput bool) error {
	params := map[string]any{"allow": allow}
	if sessionName != "" {
		params["session"] = sessionName
	}
	if window != "" {
		params["window"] = window
	}
	if add {
		params["add"] = true
	}
	raw, err := localVerb("set-lead-answers", params, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(raw, true)
	}
	var res struct {
		Panes []struct {
			Window string   `json:"window"`
			Name   string   `json:"name"`
			Allow  []string `json:"allow"`
		} `json:"panes"`
		Warning string `json:"warning"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	for _, p := range res.Panes {
		who := shortWindowID(p.Window)
		if n := plainLine(p.Name); n != "" {
			who += " (" + n + ")"
		}
		fmt.Printf("Pane %s %s.\n", who, leadAnswerWords(p.Allow))
	}
	printVerbWarning(res.Warning)
	return nil
}

func leadAnswerWords(allow []string) string {
	var what []string
	for _, k := range allow {
		switch k {
		case session.LeadAnswerStartup:
			what = append(what, "the start-up prompts")
		case session.LeadAnswerTools:
			what = append(what, "the tool calls")
		}
	}
	if len(what) == 0 {
		return "answers no prompt of the agents it starts"
	}
	return "answers " + strings.Join(what, " and ") + " of the agents it starts"
}
