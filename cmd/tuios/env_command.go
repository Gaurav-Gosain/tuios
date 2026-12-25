package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Gaurav-Gosain/tuios/internal/direnv"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func newEnvCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "env",
		Short: "Approve the variables in .tuios-env files",
	}
	cmd.AddCommand(newEnvApproveCommand(), newEnvRevokeCommand(), newEnvListCommand())
	return cmd
}

func envFilePath(args []string) (string, error) {
	p := "."
	if len(args) > 0 {
		p = args[0]
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if fi, err := os.Lstat(abs); err == nil && fi.IsDir() {
		abs = filepath.Join(abs, direnv.FileName)
	}
	if filepath.Base(abs) != direnv.FileName {
		return "", errfmt.Errorf("%s is not a %s file", abs, direnv.FileName)
	}
	return abs, nil
}

func showEnvFile(w io.Writer, a session.DirEnvAsk) {
	fmt.Fprintln(w, a.Path)
	for _, p := range a.Problems {
		fmt.Fprintf(w, "  %s.\n", p)
	}
	fmt.Fprintln(w)
	for i, line := range strings.Split(strings.TrimSuffix(a.Content, "\n"), "\n") {
		fmt.Fprintf(w, "%4d  %s\n", i+1, direnv.Visible(line))
	}
	fmt.Fprintln(w)
}

func newEnvApproveCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "approve [PATH]",
		Short: "Show a .tuios-env file and approve its text",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := envFilePath(args)
			if err != nil {
				return err
			}
			var shown struct {
				File session.DirEnvAsk `json:"file"`
			}
			if err := localVerbInto("env-show", map[string]any{"path": path}, 0, false, &shown); err != nil {
				return err
			}
			a := shown.File
			w := cmd.OutOrStdout()
			if a.Reason != "" {
				return errfmt.Errorf("tuios cannot use %s: %s", path, a.Reason)
			}
			if a.Approved {
				fmt.Fprintf(w, "You already approved %s.\n", path)
				return nil
			}
			inPane := os.Getenv(envvars.PaneID) != ""
			if !inPane {
				showEnvFile(w, a)
				if !yes {
					if !term.IsTerminal(int(os.Stdin.Fd())) {
						return errors.New("type yes to approve, and this command has no terminal. Run it in a terminal, or add --yes")
					}
					fmt.Fprint(w, "New shells in this folder get these variables. Type yes to approve: ")
					answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
					if strings.TrimSpace(answer) != "yes" {
						fmt.Fprintln(w, "Nothing was approved.")
						return nil
					}
				}
			}
			raw, err := localVerb("env-approve", map[string]any{"path": path, "hash": a.Hash}, 0, false)
			if err != nil && inPane && verbCode(err, session.ErrVerbForbidden) {
				fmt.Fprintln(cmd.ErrOrStderr(), "The approval panel is open on the screen. Approve the file there. Nothing is approved yet.")
				return exitStatusError(1)
			}
			if err != nil {
				return err
			}
			var done struct {
				File session.DirEnvAsk `json:"file"`
			}
			_ = jsonx.Unmarshal(raw, &done)
			fmt.Fprintf(w, "You approved %s. New shells in its folder get its variables.\n", done.File.Path)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Approve without the question. The file is still shown")
	return cmd
}

func newEnvRevokeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "revoke [PATH]",
		Short: "Stop new shells from getting the variables of a .tuios-env file",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := envFilePath(args)
			if err != nil {
				return err
			}
			var res struct {
				Revoked bool `json:"revoked"`
			}
			if err := localVerbInto("env-revoke", map[string]any{"path": path}, 0, false, &res); err != nil {
				return err
			}
			if !res.Revoked {
				fmt.Fprintf(cmd.OutOrStdout(), "%s was not approved.\n", path)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "You revoked %s. New shells do not get its variables.\n", path)
			return nil
		},
	}
}

func newEnvListCommand() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the approved .tuios-env files",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := localVerb("env-list", map[string]any{}, 0, jsonOut)
			if err != nil {
				return err
			}
			if jsonOut {
				fmt.Fprintln(cmd.OutOrStdout(), string(raw))
				return nil
			}
			var res struct {
				Files []struct {
					Path       string `json:"path"`
					Status     string `json:"status"`
					ApprovedAt string `json:"approved_at"`
				} `json:"files"`
				Warning string `json:"warning"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if res.Warning != "" {
				fmt.Fprintf(w, "Warning: %s.\n", res.Warning)
			}
			if len(res.Files) == 0 {
				fmt.Fprintln(w, "No .tuios-env file is approved.")
				return nil
			}
			for _, f := range res.Files {
				fmt.Fprintf(w, "%-9s %s  %s\n", f.Status, f.ApprovedAt, f.Path)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Print the daemon's reply as JSON")
	return cmd
}
