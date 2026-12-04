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
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/hooks"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/term"
)

var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "Print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("tuios-server", version)
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "tuios-server:", err)
		os.Exit(1)
	}
}

func run() error {
	if err := session.CheckSocketEnv(); err != nil {
		return err
	}
	if session.IsDaemonRunning() {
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
	session.InstallDaemonLogging(cfg.Foreground, cfg.LogFile)
	hooks.SetVerbose(session.GetDebugLevel() >= session.DebugBasic)

	err := session.NewDaemon(cfg).Run()
	session.RemoveTempFolders()
	return err
}
