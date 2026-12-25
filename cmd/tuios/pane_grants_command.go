package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

func newPaneGrantsCommand() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "pane-grants",
		Short: "Show what this pane may do through tuios",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runPaneGrants(jsonOutput)
		},
	}
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func newSetPaneGrantsCommand() *cobra.Command {
	var sessionName, window string
	var grants []string
	var reset, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "set-pane-grants",
		Short: "Give a pane grants, or the default back",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			switch {
			case reset && len(grants) > 0:
				return errors.New("pass --grants or --reset, not both")
			case !reset && len(grants) == 0:
				return errors.New("give --grants, comma separated, or none. Or give --reset for the default")
			}
			return runSetPaneGrants(sessionName, window, grants, reset, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "The pane, by name or id (default: this pane)")
	cmd.Flags().StringSliceVar(&grants, "grants", nil, "The grants, comma separated: read, write, mail, fan, files, task, respond, admin, or none")
	cmd.Flags().BoolVar(&reset, "reset", false, "Give the pane the default of [agents.permissions]")
	addJSONFlag(cmd, &jsonOutput)
	_ = cmd.RegisterFlagCompletionFunc("grants", completeGrantNames)
	return cmd
}

func completeGrantNames(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return append(append([]string{}, config.PaneGrantNames...), "none"), cobra.ShellCompDirectiveNoFileComp
}

func runPaneGrants(jsonOutput bool) error {
	raw, err := localVerb("pane-grants", nil, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(raw, true)
	}
	var res struct {
		Pane          bool     `json:"pane"`
		Window        string   `json:"window"`
		Session       string   `json:"session"`
		Grants        []string `json:"grants"`
		Explicit      bool     `json:"explicit"`
		Mode          string   `json:"mode"`
		DefaultGrants []string `json:"default_grants"`
		RestartNeeded bool     `json:"restart_needed"`
		WidenedNote   string   `json:"widened_note"`
		LeadAnswers   []string `json:"lead_answers"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	fmt.Print(describePaneGrants(res.Pane, res.Window, res.Session, res.Grants, res.Explicit, res.Mode, res.DefaultGrants))
	if len(res.LeadAnswers) > 0 {
		fmt.Printf("It %s.\n", leadAnswerWords(res.LeadAnswers))
	}
	if res.RestartNeeded {
		fmt.Println(restartNeededNote)
	}
	if res.WidenedNote != "" {
		fmt.Println(plainLine(res.WidenedNote))
	}
	return nil
}

const restartNeededNote = "config.toml gives panes or other machines more than this. That change applies after tuios config apply from a terminal outside tuios, or a daemon restart."

func describePaneGrants(pane bool, window, sess string, grants []string, explicit bool, mode string, defaults []string) string {
	if !pane {
		return fmt.Sprintf("This command runs in no pane of tuios, so no pane grants apply to it.\nMode %s: a pane started with no grants of its own holds %s.\n",
			plainLine(mode), grantList(defaults))
	}
	source := "the default of [agents.permissions], mode " + plainLine(mode)
	if explicit {
		source = "given to this pane"
	}
	return fmt.Sprintf("Pane %s in session %s holds %s (%s).\n", shortWindowID(window), plainLine(sess), grantList(grants), source)
}

func grantList(names []string) string {
	if len(names) == 0 {
		return "no grants"
	}
	clean := make([]string, len(names))
	for i, n := range names {
		clean[i] = plainLine(n)
	}
	return strings.Join(clean, ", ")
}

func runSetPaneGrants(sessionName, window string, grants []string, reset, jsonOutput bool) error {
	params := map[string]any{}
	if sessionName != "" {
		params["session"] = sessionName
	}
	if window != "" {
		params["window"] = window
	}
	if reset {
		params["reset"] = true
	} else {
		params["grants"] = grants
	}
	raw, err := localVerb("set-pane-grants", params, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(raw, true)
	}
	var res struct {
		Window   string   `json:"window"`
		Grants   []string `json:"grants"`
		Explicit bool     `json:"explicit"`
		Previous []string `json:"previous"`
		Warning  string   `json:"warning"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	what := grantList(res.Grants)
	if !res.Explicit {
		what += ", the default"
	}
	fmt.Printf("Pane %s now holds %s (it held %s).\n", shortWindowID(res.Window), what, grantList(res.Previous))
	printVerbWarning(res.Warning)
	return nil
}

func printVerbWarning(text string) {
	if text != "" {
		fmt.Fprintln(os.Stderr, "Warning: "+plainLine(text))
	}
}
