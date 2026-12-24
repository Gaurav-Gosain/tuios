// Command tuios-server runs the tuios daemon alone: sessions, PTYs, the
// emulators, grants and file transfer, with no TUI in the binary. It is
// experimental. The one tuios binary stays the supported way to run a daemon.
//
// Build it with -tags nolipgloss,nochroma:
//
//	go build -tags nolipgloss,nochroma ./cmd/tuios-server
//
// nolipgloss gives chromekit.NoColor a type of its own, so the binary has no
// lipgloss. nochroma leaves out the syntax lexers: review-diff and
// agent-transcript send diffs with no syntax spans, and a client highlights
// them itself. Without the tags it builds and runs the same, with both in it.
//
// The daemon runs tuios helper programs from the tuios CLI: the agent
// protocol bridge, the herdr link, SSH_ASKPASS, the program resume line and a
// plugin's TUIOS_BIN. tuios-server has no CLI, so --tuios names the tuios
// binary. Without the flag it takes tuios beside its own binary, then tuios on
// PATH. With none, it logs a warning and those helpers are off. It cannot
// hand its panes over in a live upgrade, so daemon-upgrade is refused.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/hooks"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/charmbracelet/x/term"
)

var version = "dev"

const handoffRefusal = "tuios-server cannot hand over its panes. Restart it."

func main() {
	showVersion := flag.Bool("version", false, "Print the version and exit")
	tuiosPath := flag.String("tuios", "", "The tuios binary that runs the helper programs of panes")
	flag.Parse()
	if *showVersion {
		fmt.Println("tuios-server", version)
		return
	}
	if err := run(*tuiosPath); err != nil {
		fmt.Fprintln(os.Stderr, "tuios-server:", err)
		os.Exit(1)
	}
}

func run(tuiosPath string) error {
	if err := session.CheckSocketEnv(); err != nil {
		return err
	}
	tool, toolErr := findTuios(tuiosPath)
	if tuiosPath != "" && toolErr != nil {
		return toolErr
	}
	if running, err := session.DaemonAvailable(); err != nil {
		return err
	} else if running {
		return errfmt.Errorf("a daemon is already running. Stop it with 'tuios kill-server' first")
	}
	var cfg *session.DaemonConfig
	if uc, err := config.LoadUserConfig(); err == nil {
		cfg = session.DaemonConfigFromUser(uc)
	} else {
		cfg = session.DaemonConfigFromUser(nil)
	}
	cfg.Version = version
	cfg.Foreground = term.IsTerminal(os.Stderr.Fd())
	cfg.ToolBinary = func() (string, error) { return tool, toolErr }
	cfg.HandoffRefusal = handoffRefusal
	cfg.HostDialStreams = trpclient.DialLink
	session.InstallDaemonLogging(cfg.Foreground, cfg.LogFile)
	hooks.SetVerbose(session.GetDebugLevel() >= session.DebugBasic)
	if toolErr != nil {
		warning := "Warning: " + toolErr.Error() + ". The agent bridge, the herdr link, SSH_ASKPASS and program resume are off. Start tuios-server with --tuios PATH to turn them on."
		log.Print(warning)
		if !cfg.Foreground {
			fmt.Fprintln(os.Stderr, "tuios-server:", warning)
		}
	}

	err := session.NewDaemon(cfg).Run()
	session.RemoveTempFolders()
	return err
}

var errNoTuios = errors.New("tuios-server found no tuios binary beside it or on PATH")

func findTuios(given string) (string, error) {
	if given != "" {
		path, err := exec.LookPath(given)
		if err != nil {
			return "", errfmt.Errorf("--tuios %s is not a program: %w", given, err)
		}
		return filepath.Abs(path)
	}
	name := "tuios"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if self, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(self); err == nil {
			self = resolved
		}
		beside := filepath.Join(filepath.Dir(self), name)
		if path, err := exec.LookPath(beside); err == nil {
			return path, nil
		}
	}
	if path, err := exec.LookPath("tuios"); err == nil {
		return filepath.Abs(path)
	}
	return "", errNoTuios
}
