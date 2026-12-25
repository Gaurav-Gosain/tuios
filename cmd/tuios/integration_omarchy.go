package main

import (
	"errors"
	"fmt"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"io"
	"os/exec"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
)

func takeOmarchy(args []string) ([]string, bool) {
	if !slices.Contains(args, integration.OmarchyID) {
		return args, false
	}
	return sortx.DeleteFunc(slices.Clone(args), func(a string) bool { return a == integration.OmarchyID }), true
}

func omarchyRunner() integration.OmarchyRunner {
	if _, err := exec.LookPath("omarchy-shell"); err != nil {
		return nil
	}
	return func(name string, args ...string) (string, error) {
		out, err := childproc.Command(name, args...).CombinedOutput()
		if msg := strings.TrimSpace(string(out)); err != nil && msg != "" {
			err = errors.New(msg)
		}
		return string(out), err
	}
}

func selfPath() string {
	if p, _, err := stableSelfPath(); err == nil {
		return p
	}
	return "tuios"
}

func runOmarchyInstall(force bool) error {
	res, err := integration.OmarchyInstall(integration.SystemEnv(), selfPath(), omarchyRunner(), force)
	for _, n := range res.Notes {
		fmt.Println(n)
	}
	if p, onPath, perr := stableSelfPath(); perr == nil && !onPath {
		fmt.Println("Warning: the tuios on PATH is not this binary, so the widget runs " + p + ". If an upgrade moves that file, put tuios on PATH and run this again.")
	}
	return err
}

func runOmarchyUninstall() error {
	res, err := integration.OmarchyUninstall(integration.SystemEnv(), selfPath(), omarchyRunner())
	for _, n := range res.Notes {
		fmt.Println(n)
	}
	if err == nil && len(res.Notes) == 0 {
		fmt.Println("The Omarchy integration was not installed.")
	}
	return err
}

func runOmarchyStatus(w io.Writer) error {
	st, err := integration.OmarchyStatusOf(integration.SystemEnv(), selfPath())
	if err != nil {
		return err
	}
	if !st.Installed {
		fmt.Fprintln(w, "Omarchy: not set up here ("+st.Dir+" is missing).")
	}
	fmt.Fprintln(w, "Bar widget: "+map[string]string{
		"missing": "not there. Run tuios integration install omarchy.",
		"current": "current, in " + st.Plugin + ".",
		"older":   "from another tuios, in " + st.Plugin + ". Run tuios integration install omarchy to update it.",
		"foreign": st.Plugin + " holds a plugin tuios did not write.",
	}[st.PluginState])
	fmt.Fprintln(w, "Menu: "+map[string]string{
		"marked":  "the tuios row is in " + st.Menu + ".",
		"by_hand": st.Menu + " has a tuios row of your own.",
		"missing": "no tuios row in " + st.Menu + ".",
	}[st.MenuRow])
	return nil
}
