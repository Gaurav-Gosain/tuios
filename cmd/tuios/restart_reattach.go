package main

import (
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/handover"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var attachAfterRestart bool

var ranCommand, attachCommand *cobra.Command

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

func followUpgrade(e *app.UpgradeExec, next *handover.State) error {
	if next.Screen == nil {
		if e.CatchUp {
			fmt.Printf("tuios starts %s, the version the daemon runs, on session '%s'.\n", e.Version, e.Session)
		} else {
			fmt.Printf("The daemon was upgraded to %s. tuios starts it on session '%s'.\n", e.Version, e.Session)
		}
	}
	var env []string
	pass, err := handover.Pass(next)
	switch {
	case err == nil:
		env = append(env, pass)
	case next.Screen != nil:
		handover.Return(next.Screen)
		next.Screen = nil
	}
	err = execClient(e.Binary, upgradeAttachArgs(e), env...)
	if err == nil {
		return nil
	}
	handover.Return(next.Screen)
	attach := "tuios attach " + e.Session
	if e.Host != "" {
		attach = "tuios attach --host " + e.Host + " " + e.Session
	}
	return &diagnosticError{
		What:  fmt.Sprintf("The daemon was upgraded to %s, and this window could not start %s.", e.Version, e.Binary),
		Cause: shortCause(err),
		Fix:   fmt.Sprintf("run '%s'. Your programs keep running.", attach),
		Err:   err,
	}
}

func upgradeAttachArgs(e *app.UpgradeExec) []string {
	args := carriedFlags()
	args = append(args, "attach", "--after-upgrade="+e.Version)
	if e.CatchUp {
		args = append(args, "--after-catch-up")
	}
	if e.Host != "" {
		args = append(args, "--host="+e.Host)
	}
	return append(args, "--", e.Session)
}

var attachOwnFlags = map[string]bool{"create": true, "host": true, "ssh": true, "hold": true, "force": true, "detach-others": true, "terminal-mode": true, "after-restart": true, "after-upgrade": true, "after-catch-up": true}

func carriedFlags() []string {
	if ranCommand == nil || attachCommand == nil {
		return nil
	}
	var out []string
	persistent := ranCommand.Root().PersistentFlags()
	ranCommand.Flags().Visit(func(f *pflag.Flag) {
		root := persistent.Lookup(f.Name) != nil && f.Name != "cpuprofile"
		if root || (!attachOwnFlags[f.Name] && attachCommand.Flags().Lookup(f.Name) != nil) {
			out = append(out, "--"+f.Name+"="+f.Value.String())
		}
	})
	return out
}

func appRestartFailure(f *app.RestartFailure) error {
	return &diagnosticError{What: f.What, Fix: strings.TrimSuffix(strings.TrimSpace(f.Fix), ".") + "."}
}
