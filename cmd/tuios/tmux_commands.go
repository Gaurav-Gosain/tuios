package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/tmuxcompat"
)

func tmuxShimDir() (string, error) {
	sock, err := session.GetSocketPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(sock), "tmux"), nil
}

func isTmuxName(arg0 string) bool {
	base := strings.ToLower(filepath.Base(arg0))
	return base == "tmux" || base == "tmux.exe"
}

func selfExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		return r
	}
	return exe
}

func runAsTmux(args []string) int {
	dir, err := tmuxShimDir()
	if err != nil {
		dir = ""
	}
	g, _, perr := tmuxcompat.ParseGlobal(args)
	ours := false
	if perr == nil {
		ours = tmuxcompat.ForShim(g, os.Getenv("TMUX"), dir)
	} else {
		ours = dir != "" && tmuxcompat.SocketFromTmux(os.Getenv("TMUX")) == tmuxcompat.SocketPath(dir)
	}
	if !ours && dir != "" && tmuxcompat.InShimDir(tmuxcompat.ExplicitSocket(args), dir) {
		ours = true
	}
	if ours {
		return runTmuxShim(args, dir)
	}
	real, err := tmuxcompat.FindRealTmux(os.Getenv("PATH"), dir, selfExe())
	if err != nil {
		fmt.Fprintln(os.Stderr, "tmux: this is the tuios tmux shim, and the call is not for it (TMUX does not name it); "+err.Error())
		return 1
	}
	c := exec.Command(real, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

type lazyCaller struct {
	client *session.VerbClient
	socket string
}

func (l *lazyCaller) Call(verb string, params any) (json.RawMessage, error) {
	return l.CallWithTimeout(verb, params, 0)
}

func (l *lazyCaller) CallWithTimeout(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	if l.client == nil {
		c, err := dialVerb()
		if err != nil {
			if de, ok := errors.AsType[*diagnosticError](err); ok && de.Status == noDaemonStatus && l.socket != "" {
				return nil, errfmt.Errorf("no server running on %s", l.socket)
			}
			return nil, err
		}
		l.client = c
	}
	var raw json.RawMessage
	var err error
	if timeout > 0 {
		raw, err = l.client.CallWithTimeout(verb, params, timeout)
	} else {
		raw, err = l.client.Call(verb, params)
	}
	if err != nil {
		return nil, explainVerbError(verb, err)
	}
	return raw, nil
}

func (l *lazyCaller) close() {
	if l.client != nil {
		_ = l.client.Close()
	}
}

func runTmuxShim(args []string, dir string) int {
	caller := &lazyCaller{}
	if dir != "" {
		caller.socket = tmuxcompat.SocketPath(dir)
	}
	defer caller.close()
	cwd, _ := os.Getwd()
	pid := 0
	if parts := strings.Split(os.Getenv("TMUX"), ","); len(parts) > 1 {
		pid, _ = strconv.Atoi(parts[1])
	}
	var holderEnv []string
	for _, k := range []string{tmuxcompat.EnvLog, tmuxcompat.EnvLogAll} {
		if v := os.Getenv(k); v != "" {
			holderEnv = append(holderEnv, k+"="+v)
		}
	}
	sess, window := os.Getenv(envvars.Session), os.Getenv(envvars.PaneID)
	shim := &tmuxcompat.Shim{
		Caller:      caller,
		Session:     sess,
		AllSessions: sess == "" && window == "",
		Window:      window,
		Shell:       os.Getenv("SHELL"),
		Environ:     os.Environ(),
		Stdin:       os.Stdin,
		Subscribe:   subscribeVerb,
		TmuxPane:    os.Getenv("TMUX_PANE"),
		Cwd:         cwd,
		Exe:         selfExe(),
		Dir:         dir,
		ServerPID:   pid,
		HolderEnv:   holderEnv,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		Log:         tmuxcompat.LoggerFromEnv(os.Getenv),
	}
	if dir != "" {
		if err := tmuxcompat.EnsureDir(dir); err != nil {
			fmt.Fprintln(os.Stderr, "tmux: "+err.Error())
			return 1
		}
	}
	return shim.Run(args)
}

type verbStream struct{ client *session.VerbClient }

func (v verbStream) Next() ([]byte, error) { return v.client.ReadEventLine(0) }
func (v verbStream) Close() error          { return v.client.Close() }

func subscribeVerb(params map[string]any) (tmuxcompat.EventStream, error) {
	c, err := dialVerb()
	if err != nil {
		return nil, err
	}
	if _, err := c.Call("subscribe", params); err != nil {
		_ = c.Close()
		return nil, err
	}
	return verbStream{c}, nil
}

func newTmuxCommand() *cobra.Command {
	return &cobra.Command{
		Use:                "tmux [tmux arguments]",
		Short:              "Answer a tmux command in tuios (the tmux shim)",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := applyLeadingServerFlag(args)
			if err != nil {
				return err
			}
			if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
				return cmd.Help()
			}
			dir, err := tmuxShimDir()
			if err != nil {
				return err
			}
			if code := runTmuxShim(args, dir); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}
}

func newTmuxShimCommand() *cobra.Command {
	var logPath string
	var logAll bool
	cmd := &cobra.Command{
		Use:   "tmux-shim [-- command [args...]]",
		Short: "Run a command that drives tmux against this tuios session instead",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if runtime.GOOS == "windows" {
				return errors.New("tuios tmux-shim is not available on Windows")
			}
			window := os.Getenv(envvars.PaneID)
			if os.Getenv(envvars.Session) == "" || window == "" {
				return errors.New("tuios tmux-shim runs in a tuios pane: TUIOS_SESSION and TUIOS_PANE_ID are not set here")
			}
			dir, err := tmuxShimDir()
			if err != nil {
				return err
			}
			if err := tmuxcompat.EnsureDir(dir); err != nil {
				return err
			}
			exe := selfExe()
			if exe == "" {
				return errors.New("cannot find the tuios binary to link as tmux. Run tuios tmux-shim by its full path")
			}
			if err := tmuxcompat.InstallLink(dir, exe); err != nil {
				return errfmt.Errorf("install the tmux link: %w", err)
			}
			if logPath != "" {
				if abs, err := filepath.Abs(logPath); err == nil {
					logPath = abs
				}
			}
			env := tmuxcompat.LauncherEnv(os.Environ(), dir, window, logPath, logAll)
			if len(args) == 0 {
				shell := os.Getenv("SHELL")
				if shell == "" {
					shell = "/bin/sh"
				}
				args = []string{shell}
			}
			return tmuxcompat.ExecCommand(args, env)
		},
	}
	cmd.Flags().SetInterspersed(false)
	cmd.Flags().StringVar(&logPath, "log", "", "record shim calls in this file instead of $XDG_STATE_HOME/tuios/tmux-shim.log")
	cmd.Flags().BoolVar(&logAll, "log-all", false, "record every tmux call, not only the ones the shim could not fully answer")
	return cmd
}

func newTmuxPaneCommand() *cobra.Command {
	var dir string
	var env []string
	cmd := &cobra.Command{
		Use:    "tmux-pane --dir DIR [--env KEY=VALUE]... -- [command...]",
		Short:  "Hold a pane the tmux shim opened (internal)",
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if dir == "" {
				return errors.New("--dir is required")
			}
			window := os.Getenv(envvars.PaneID)
			os.Exit(tmuxcompat.RunPane(tmuxcompat.PaneOptions{
				Dir:     dir,
				Window:  window,
				Command: args,
				Env:     env,
				Shell:   os.Getenv("SHELL"),
				Authorize: func(peerPID int, peerStart uint64) error {
					caller := &lazyCaller{}
					defer caller.close()
					return tmuxcompat.RespawnAllowed(caller, peerPID, peerStart, window)
				},
			}))
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "the shim's runtime directory")
	cmd.Flags().StringArrayVar(&env, "env", nil, "KEY=VALUE for the pane's processes")
	return cmd
}
