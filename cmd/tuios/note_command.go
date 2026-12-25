package main

import (
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

func newNoteCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "note",
		Short: "Set, read or clear the return note of a session or a pane",
	}
	cmd.AddCommand(newNoteSetCommand(), newNoteGetCommand(), newNoteClearCommand())
	return cmd
}

func noteFlags(cmd *cobra.Command, sessionName, window *string) {
	addSessionFlag(cmd, sessionName)
	addWindowFlag(cmd, window, "A pane by name or id, for the pane's note (default: the session's note)")
}

func newNoteSetCommand() *cobra.Command {
	var sessionName, window string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "set TEXT...",
		Short: "Set the note",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runSetNote(sessionName, window, strings.Join(args, " "), jsonOutput)
		},
	}
	noteFlags(cmd, &sessionName, &window)
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func newNoteGetCommand() *cobra.Command {
	var sessionName, window string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Print the note",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runGetNote(sessionName, window, jsonOutput)
		},
	}
	noteFlags(cmd, &sessionName, &window)
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func newNoteClearCommand() *cobra.Command {
	var sessionName, window string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "clear",
		Short: "Remove the note",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runSetNote(sessionName, window, "", jsonOutput)
		},
	}
	noteFlags(cmd, &sessionName, &window)
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func noteParams(sessionName, window string) map[string]any {
	p := map[string]any{"session": sessionName}
	if window != "" {
		p["window"] = window
	}
	return p
}

func runSetNote(sessionName, window, note string, jsonOutput bool) error {
	p := noteParams(sessionName, window)
	p["note"] = note
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	raw, err := t.client.Call("set-note", t.params(p))
	if err != nil {
		return reportVerbError(t.explain("set-note", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Note    string `json:"note"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	what := "session " + res.Session
	if res.Window != "" {
		what = "pane " + window + " in session " + res.Session
	}
	if res.Note == "" {
		fmt.Printf("Removed the note of %s.\n", what)
		return nil
	}
	fmt.Printf("Set the note of %s: %s\n", what, res.Note)
	return nil
}

func runGetNote(sessionName, window string, jsonOutput bool) error {
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	raw, err := t.client.Call("get-note", t.params(noteParams(sessionName, window)))
	if err != nil {
		return reportVerbError(t.explain("get-note", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res struct {
		Note string `json:"note"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if res.Note != "" {
		fmt.Println(res.Note)
	}
	return nil
}
