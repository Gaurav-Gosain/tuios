package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

func newTrustedReposCommand() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "trusted-repos",
		Short: "List the repositories whose work folders start trusted",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return runTrustedRepos(session.TrustedReposList, "", jsonOutput)
		},
	}
	cmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "Output result as JSON")
	for _, sub := range []struct{ action, short string }{
		{session.TrustedReposAdd, "Trust every work folder of a repository"},
		{session.TrustedReposRemove, "Stop trusting the work folders of a repository"},
	} {
		cmd.AddCommand(&cobra.Command{
			Use:   sub.action + " [path]",
			Short: sub.short,
			Long:  sub.short + ".\n\nThe path is any folder of the repository. Without a path, it is the current\nfolder.",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				path := "."
				if len(args) == 1 {
					path = args[0]
				}
				abs, err := filepath.Abs(path)
				if err != nil {
					return err
				}
				return runTrustedRepos(sub.action, abs, jsonOutput)
			},
		})
	}
	return cmd
}

func runTrustedRepos(action, repo string, jsonOutput bool) error {
	params := map[string]any{"action": action}
	if repo != "" {
		params["repo"] = repo
	}
	raw, err := localVerb("trusted-repos", params, 0, jsonOutput)
	if err != nil {
		return err
	}
	if jsonOutput {
		return printVerbResult(raw, true)
	}
	var res struct {
		Repo  string                `json:"repo"`
		Repos []session.TrustedRepo `json:"repos"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	switch action {
	case session.TrustedReposAdd:
		fmt.Printf("Agents now start trusted in every work folder of %s.\n", plainLine(res.Repo))
		return nil
	case session.TrustedReposRemove:
		fmt.Printf("Removed %s. A new agent asks about its folders again.\n", plainLine(res.Repo))
		return nil
	}
	if len(res.Repos) == 0 {
		fmt.Println("You trust no repository. Add one with tuios trusted-repos add PATH.")
		return nil
	}
	for _, r := range res.Repos {
		fmt.Printf("%s  since %s\n", plainLine(r.Path), time.Unix(0, r.AddedAt).Format("2006-01-02"))
	}
	return nil
}
