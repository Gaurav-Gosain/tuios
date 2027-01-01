package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

func newTourCommand() *cobra.Command {
	var sessionName string
	cmd := &cobra.Command{
		Use:     "tour [name]",
		GroupID: groupGettingStarted,
		Short:   "Show me around: a short tour on your own screen",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := callTour(sessionName, args)
			if len(args) == 0 {
				listTours(cmd.OutOrStdout(), result)
				return nil
			}
			if tour.Find(args[0]) == nil {
				return errors.New("there is no tour with the name " + args[0] + ". Run tuios tour for a list")
			}
			switch {
			case err != nil:
				return errors.New("a tour needs an open tuios. Type tuios, then run this command in a pane")
			case !result.Success:
				return errors.New(result.Message)
			}
			return nil
		},
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			var out []string
			if len(args) == 0 {
				for _, t := range shownTours(nil) {
					out = append(out, t.ID+"\t"+t.Title)
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
	}
	addSessionFlag(cmd, &sessionName)
	return cmd
}

func callTour(sessionName string, args []string) (*session.CommandResultPayload, error) {
	if err := requireDaemon(); err != nil {
		return nil, err
	}
	client := session.NewClient(&session.ClientConfig{Version: version})
	if err := client.Connect(); err != nil {
		return nil, err
	}
	defer func() { _ = client.Close() }()
	return clientCall(client, sessionName, app.TourCommand, args...)
}

func shownTours(result *session.CommandResultPayload) []*tour.Tour {
	ids := ""
	if result != nil && result.Success {
		ids, _ = result.Data["tours"].(string)
	}
	shown := strings.Fields(ids)
	var out []*tour.Tour
	for _, t := range tour.All() {
		here := len(shown) == 0 && t.Needs != "agents"
		for _, id := range shown {
			here = here || id == t.ID
		}
		if here {
			out = append(out, t)
		}
	}
	return out
}

func listTours(w io.Writer, result *session.CommandResultPayload) {
	advanced := false
	for _, t := range shownTours(result) {
		if t.Advanced() && !advanced {
			_, _ = fmt.Fprintln(w, "\nAdvanced tours")
			advanced = true
		}
		_, _ = fmt.Fprintf(w, "%-12s%s\n", t.ID, t.About)
	}
	_, _ = fmt.Fprintln(w, "\nStart one with tuios tour NAME.")
}
