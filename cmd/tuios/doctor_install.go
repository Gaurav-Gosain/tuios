package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/release"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

func newDoctorInstallCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Check the installation, PATH and running daemon",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			facts, err := (updateOptions{}).resolveFacts()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			prov := release.Detect(*facts)
			fmt.Fprintf(out, "Running %s from %s (%s).\n", facts.Version, facts.Path, prov.What)
			if prov.Fix != "" {
				fmt.Fprintf(out, "Update instructions: %s\n", prov.Fix)
			}
			checkInstallPath(out, facts.Path)
			checkPlatformInstall(out, facts.Path, prov.Replaceable)
			if up, err := session.DaemonAvailable(); err != nil {
				fmt.Fprintf(out, "Cannot check the daemon. Run '%s'. %v\n", serverCommand("daemon service-status"), err)
			} else if up {
				if d, err := reachDaemon(); err != nil {
					fmt.Fprintf(out, "Cannot read the daemon version. Run '%s'. %v\n", serverCommand("daemon service-status"), err)
				} else if strings.TrimPrefix(d.Version, "v") != strings.TrimPrefix(version, "v") {
					fmt.Fprintf(out, "The daemon runs %s. Run '%s' to check compatibility.\n", d.Version, serverCommand("daemon upgrade --check"))
				}
			}
			return nil
		},
	}
}

func checkInstallPath(out io.Writer, exe string) {
	name := release.ExecutableName("tuios")
	first, err := exec.LookPath(name)
	switch {
	case (err != nil || !sameFile(first, exe)) && filepath.Base(exe) != name:
		fmt.Fprintf(out, "PATH does not select %s as %s. Use its full path or link it as %s on PATH.\n", exe, name, name)
	case err != nil:
		fmt.Fprintf(out, "PATH cannot find tuios. Add %s to PATH.\n", filepath.Dir(exe))
	case !sameFile(first, exe):
		fmt.Fprintf(out, "PATH selects %s. Put %s first to use this build.\n", first, filepath.Dir(exe))
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name)
		if _, err := os.Readlink(path); err == nil {
			if _, err := os.Stat(path); os.IsNotExist(err) {
				fmt.Fprintf(out, "Broken link at %s. Repair the link or reinstall tuios.\n", path)
				continue
			}
		}
		if _, err := exec.LookPath(path); err == nil && !sameFile(path, first) && !sameFile(path, exe) {
			fmt.Fprintf(out, "Another copy is on PATH at %s. Check the order of your PATH folders.\n", path)
		}
	}
}
