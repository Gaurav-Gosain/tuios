package main

import (
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var attachAfterRestart bool

var (
	ranCommand        *cobra.Command
	attachCommand     *cobra.Command
	savedCarriedFlags []string
)

func snapshotCarriedFlags() {
	savedCarriedFlags = carriedFlags()
}

func reattachAfterRestart(e *app.RestartExec) error {
	fmt.Printf("The daemon restarted. tuios attaches to session '%s' again.\n", e.Session)
	return execClient(e.Binary, restartAttachArgs(e.Session))
}

func restartAttachArgs(session string) []string {
	args := carriedFlags()
	return append(args, "attach", "--after-restart", "--", session)
}

var (
	attachAfterUpgrade string
	attachAfterCatchUp bool
)

func followUpgrade(e *app.UpgradeExec) error {
	if e.CatchUp {
		fmt.Printf("tuios starts %s, the version the daemon runs, on session '%s'.\n", e.Version, e.Session)
	} else {
		fmt.Printf("The daemon was upgraded to %s. tuios starts it on session '%s'.\n", e.Version, e.Session)
	}
	return execClient(e.Binary, upgradeAttachArgs(e.Session, e.Version, e.CatchUp))
}

func upgradeAttachArgs(session, version string, catchUp bool) []string {
	args := carriedFlags()
	args = append(args, "attach", "--after-upgrade="+version)
	if catchUp {
		args = append(args, "--after-catch-up")
	}
	return append(args, "--", session)
}

var attachOwnFlags = map[string]bool{"create": true, "host": true, "ssh": true, "hold": true, "force": true, "detach-others": true, "terminal-mode": true, "after-restart": true, "after-upgrade": true, "after-catch-up": true}

func carriedFlags() []string {
	if ranCommand == nil || attachCommand == nil {
		return append([]string(nil), savedCarriedFlags...)
	}
	var out []string
	persistent := ranCommand.Root().PersistentFlags()
	ranCommand.Flags().Visit(func(f *pflag.Flag) {
		if f.Name == "cpuprofile" {
			return
		}
		root := persistent.Lookup(f.Name) != nil
		if root || (!attachOwnFlags[f.Name] && attachCommand.Flags().Lookup(f.Name) != nil) {
			out = append(out, "--"+f.Name+"="+f.Value.String())
		}
	})
	return out
}

func appRestartFailure(f *app.RestartFailure) error {
	return &diagnosticError{What: f.What, Fix: strings.TrimSuffix(strings.TrimSpace(f.Fix), ".") + "."}
}

func afterUpgradeFor(host string) string {
	if host != "" {
		return ""
	}
	return attachAfterUpgrade
}
