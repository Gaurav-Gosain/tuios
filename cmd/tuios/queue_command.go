package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

func newQueueCommand() *cobra.Command {
	var sessionName, window, requestID string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "queue [flags] TEXT...",
		Short: "Queue a message for an agent, typed when it comes to rest",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runQueuePrompt(sessionName, window, requestID, strings.Join(args, " "), jsonOutput)
		},
	}
	addRequestID(cmd, &requestID)
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "The agent's pane, by name or id (default: the focused pane)")
	addJSONFlag(cmd, &jsonOutput)
	cmd.AddCommand(newQueueListCommand(), newQueueRemoveCommand())
	return cmd
}

func newQueueListCommand() *cobra.Command {
	var sessionName, window string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:     "ls",
		Aliases: []string{"list"},
		Short:   "List the messages waiting for agents",
		Args:    cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runQueueList(os.Stdout, sessionName, window, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName, "Session to list (default: this pane's, else the most recently active)")
	addWindowFlag(cmd, &window, "Only this pane, by name or id")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func newQueueRemoveCommand() *cobra.Command {
	var sessionName, window string
	var all, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "rm [ID | --all]",
		Short: "Drop queued messages before they are typed",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			switch {
			case all && len(args) > 0:
				return errors.New("pass an id or --all, not both")
			case !all && len(args) == 0:
				return errors.New("name the message to drop by its id (see tuios queue ls), or pass --all")
			}
			id := ""
			if len(args) > 0 {
				id = args[0]
			}
			return runQueueRemove(sessionName, window, id, all, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "The pane, by name or id")
	cmd.Flags().BoolVar(&all, "all", false, "Drop every message queued for the pane that you may drop")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runQueuePrompt(sessionName, window, requestID, text string, jsonOutput bool) error {
	if err := checkRequestID(requestID, sessionName, window); err != nil {
		return err
	}
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	params := t.params(map[string]any{"text": text})
	if t.window != "" {
		params["window"] = t.window
	}
	if requestID != "" {
		params["client_id"] = requestID
	}
	raw, err := t.client.Call("queue-prompt", params)
	if err != nil {
		return reportVerbError(t.explain("queue-prompt", err), jsonOutput)
	}
	warnUnsaved(raw)
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res struct {
		ID         string `json:"id"`
		Position   int    `json:"position"`
		Queued     int    `json:"queued"`
		Delivering bool   `json:"delivering"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	fmt.Println(describeQueued(res.ID, window, res.Position, res.Delivering) + t.on())
	fmt.Print(answerHint(sessionName, window, res.ID, true))
	return nil
}

func warnUnsaved(raw json.RawMessage) {
	var res struct {
		Saved   *bool  `json:"saved"`
		Warning string `json:"warning"`
	}
	if jsonx.Unmarshal(raw, &res) == nil && res.Saved != nil && !*res.Saved && res.Warning != "" {
		fmt.Fprintln(os.Stderr, "Warning: "+plainLine(res.Warning))
	}
}

func describeQueued(id, window string, position int, delivering bool) string {
	target := "the focused pane"
	if window != "" {
		target = plainLine(window)
	}
	switch {
	case delivering:
		return fmt.Sprintf("Queued %s for %s. The agent is at rest, so it is typed now.", plainLine(id), target)
	case position <= 1:
		return fmt.Sprintf("Queued %s for %s. It is typed when the agent comes to rest.", plainLine(id), target)
	default:
		return fmt.Sprintf("Queued %s for %s, number %d in line. Each is typed at the agent's next rest.", plainLine(id), target, position)
	}
}

type queueRow struct {
	ID      string `json:"id"`
	Window  string `json:"window"`
	Name    string `json:"name"`
	At      int64  `json:"at"`
	By      string `json:"by"`
	From    string `json:"from"`
	Preview string `json:"preview"`
	State   string `json:"state"`
	Waits   string `json:"waits"`
}

func runQueueList(w io.Writer, sessionName, window string, jsonOutput bool) error {
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	params := t.params(nil)
	if t.window != "" {
		params["window"] = t.window
	}
	raw, err := t.client.Call("list-queued", params)
	if err != nil {
		return reportVerbError(t.explain("list-queued", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res struct {
		Session  string         `json:"session"`
		Entries  []queueRow     `json:"entries"`
		Warnings []attentionRow `json:"warnings"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	return printQueueRows(w, res.Session+t.on(), res.Entries, res.Warnings)
}

func printQueueWarnings(w io.Writer, warnings []attentionRow) error {
	for _, it := range warnings {
		if _, err := fmt.Fprintf(w, "%s/%s  %s\n", plainLine(it.Session), plainLine(it.Name), plainLine(it.Summary)); err != nil {
			return err
		}
	}
	return nil
}

func printQueueRows(w io.Writer, where string, rows []queueRow, warnings []attentionRow) error {
	if err := printQueueWarnings(w, warnings); err != nil {
		return err
	}
	if len(rows) == 0 && len(warnings) > 0 {
		return nil
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintf(w, "Nothing is queued in session %s.\n", plainLine(where))
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTATE\tBY\tAGE\tPANE\tMESSAGE")
	for _, r := range rows {
		by := r.By
		if len(by) > 12 && !strings.HasPrefix(by, "link:") {
			by = shortWindowID(by)
		}
		pane := r.Name
		if pane == "" {
			pane = shortWindowID(r.Window)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", plainLine(r.ID), plainLine(r.State), plainLine(by), agoOf(r.At), plainLine(pane), plainLine(r.Preview))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, r := range rows {
		if r.Waits == "" {
			continue
		}
		warned := false
		for _, it := range warnings {
			if it.Queued != "" && it.Queued == r.ID && it.Window == r.Window && it.Summary == r.Waits {
				warned = true
				break
			}
		}
		if !warned {
			if _, err := fmt.Fprintf(w, "%s waits: %s.\n", plainLine(r.ID), strings.TrimSuffix(plainLine(r.Waits), ".")); err != nil {
				return err
			}
		}
	}
	return nil
}

func runQueueRemove(sessionName, window, id string, all, jsonOutput bool) error {
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	params := t.params(nil)
	if t.window != "" {
		params["window"] = t.window
	}
	if all {
		params["all"] = true
	} else {
		params["id"] = id
	}
	raw, err := t.client.Call("cancel-queued", params)
	if err != nil {
		return reportVerbError(t.explain("cancel-queued", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res struct {
		Cancelled []string `json:"cancelled"`
		Queued    int      `json:"queued"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	switch len(res.Cancelled) {
	case 0:
		fmt.Printf("Nothing was dropped%s. %d still queued.\n", t.on(), res.Queued)
	case 1:
		fmt.Printf("Dropped %s%s. %d still queued.\n", plainLine(res.Cancelled[0]), t.on(), res.Queued)
	default:
		fmt.Printf("Dropped %d messages%s. %d still queued.\n", len(res.Cancelled), t.on(), res.Queued)
	}
	return nil
}
