package main

import (
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/projectnotice"
	"github.com/Gaurav-Gosain/tuios/internal/tape/trust"
	"github.com/spf13/cobra"
)

func newNoticeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "notice",
		Short: "Show or trust the notice of a project",
		Long: `A project can keep a short notice in .tuios/notice.md. tuios shows it in a
card when a session opens in the project. The card shows only after you
trust the file. An edit to the file takes the trust away.

The file is Markdown. It can start with TOML between two +++ lines:

  +++
  title = "Before you push"
  show = "always"
  +++

show is "once" (the default) or "always". A notice with show = "once" shows
again after an edit.`,
		Example: `  tuios notice show
  tuios notice trust
  tuios notice trust ~/src/app`,
	}
	cmd.AddCommand(newNoticeShowCommand(), newNoticeTrustCommand())
	return cmd
}

func noticeFor(args []string) (projectnotice.Notice, *trust.Store, error) {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}
	if dir == "." {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	}
	path, ok := projectnotice.Find(dir)
	if !ok {
		return projectnotice.Notice{}, nil, errfmt.Errorf("no .tuios/notice.md in %s or a folder above it", dir)
	}
	store, err := trust.Load()
	if err != nil {
		return projectnotice.Notice{}, nil, err
	}
	return projectnotice.Check(store, path), store, nil
}

func newNoticeShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show [DIR]",
		Short: "Print the notice of a project and whether you trust it",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, _, err := noticeFor(args)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "%s (%s)\n\n", n.Path, n.Status)
			if n.Status == trust.StatusIneligible {
				return errfmt.Errorf("tuios cannot trust this file: %s", n.Reason)
			}
			_, err = w.Write(n.Raw)
			return err
		},
	}
}

func newNoticeTrustCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "trust [DIR]",
		Short: "Print the notice of a project and trust it",
		Long: `Print the notice of a project, then trust that exact text. tuios shows the
notice when a session opens in the project. Read the text before you trust it.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, store, err := noticeFor(args)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			switch n.Status {
			case trust.StatusIneligible:
				return errfmt.Errorf("tuios cannot trust %s: %s", n.Path, n.Reason)
			case trust.StatusTrusted:
				fmt.Fprintf(w, "You already trust %s.\n", n.Path)
				return nil
			}
			if _, err := w.Write(n.Raw); err != nil {
				return err
			}
			if err := store.Trust(n.Path, n.Hash); err != nil {
				return err
			}
			fmt.Fprintf(w, "\nYou trust %s. tuios shows it when a session opens in %s.\n", n.Path, n.Root)
			return nil
		},
	}
}
