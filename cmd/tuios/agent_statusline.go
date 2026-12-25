package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agenthook"

	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const agentStatusLineDeadline = 300 * time.Millisecond

type agentStatusLineOptions struct {
	session     string
	window      string
	then        string
	explain     bool
	turnEnd     bool
	timeout     time.Duration
	integration int
}

type agentStatusLineIO struct {
	stdin    io.Reader
	stdinTTY bool
	stdout   io.Writer
	stderr   io.Writer
	getenv   func(string) string
	dial     func() (verbCaller, error)
	self     func() (sid int, ancestors []int)
	stampDir func() (string, error)
	now      func() time.Time
	runThen  func(ctx context.Context, command string, stdin []byte, stdout, stderr io.Writer) int
}

func newAgentStatusLineCommand() *cobra.Command {
	var o agentStatusLineOptions
	cmd := &cobra.Command{
		Use:   "agent-statusline <harness>",
		Short: "Feed a harness's status line to the pane's agent metadata",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			code := runAgentStatusLine(o, args[0], agentStatusLineIO{
				stdin:    os.Stdin,
				stdinTTY: term.IsTerminal(int(os.Stdin.Fd())),
				stdout:   os.Stdout,
				stderr:   os.Stderr,
				getenv:   os.Getenv,
				dial: func() (verbCaller, error) {
					c, err := session.DialVerbClientAs(version)
					if err != nil {
						return nil, err
					}
					return c, nil
				},
				self:     integration.SelfProcess,
				stampDir: statusLineStampDir,
				now:      time.Now,
				runThen:  runStatusLineThen,
			})
			if code != 0 {
				return &statusError{code: code}
			}
			return nil
		},
	}
	addSessionFlag(cmd, &o.session, "Session of the pane to report for (default: TUIOS_SESSION)")
	addWindowFlag(cmd, &o.window, "Pane to report for (default: TUIOS_PANE_ID, then the controlling terminal, then the parent processes)")
	cmd.Flags().StringVar(&o.then, "then", "", "Your own status line command: run with the same stdin, its output printed unchanged")
	cmd.Flags().BoolVar(&o.explain, "explain", false, "Print what was decided and why to stderr")
	cmd.Flags().BoolVar(&o.turnEnd, "turn-end", false, "The turn just ended: send changed values now, whatever the interval")
	cmd.Flags().DurationVar(&o.timeout, "timeout", agentStatusLineDeadline, "Give up on the daemon after this long")
	cmd.Flags().IntVar(&o.integration, "integration", 0, "Version marker of a managed entry. tuios ignores it")
	_ = cmd.Flags().MarkHidden("integration")
	return cmd
}

func runAgentStatusLine(o agentStatusLineOptions, harness string, sio agentStatusLineIO) int {
	var payload []byte
	if sio.stdin != nil && !sio.stdinTTY {
		payload, _ = io.ReadAll(io.LimitReader(sio.stdin, integration.StatusLineMaxPayload))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	thenDone := make(chan int, 1)
	if o.then != "" && sio.runThen != nil {
		go func() { thenDone <- sio.runThen(ctx, o.then, payload, sio.stdout, sio.stderr) }()
	} else {
		thenDone <- 0
	}

	timeout := o.timeout
	if timeout <= 0 {
		timeout = agentStatusLineDeadline
	}
	done := make(chan agenthook.StatusLineOutcome, 1)
	go func() {
		done <- agenthook.ReportStatusLine(agenthook.StatusLineOptions{Session: o.session, Window: o.window, TurnEnd: o.turnEnd}, harness, payload,
			agenthook.IO{Getenv: sio.getenv, Dial: sio.dial, Self: sio.self, StampDir: sio.stampDir, Now: sio.now})
	}()
	var out agenthook.StatusLineOutcome
	select {
	case out = <-done:
	case <-time.After(timeout):
		out = agenthook.StatusLineOutcome{Harness: harness, Error: "gave up after " + timeout.String()}
	}
	if o.explain && sio.stderr != nil {
		line, _ := jsonx.Marshal(out)
		fmt.Fprintln(sio.stderr, string(line))
	}
	return <-thenDone
}

func statusLineStampDir() (string, error) {
	sock, err := session.GetSocketPath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(sock), nil
}

func runStatusLineThen(ctx context.Context, command string, stdin []byte, stdout, stderr io.Writer) int {
	cmd := statusLineShell(ctx, command)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		if code := exit.ExitCode(); code > 0 {
			return code
		}
		return 1
	default:
		fmt.Fprintf(stderr, "tuios agent-statusline: %v\n", err)
		return 127
	}
}

func statusLineShell(ctx context.Context, command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		if sh, err := exec.LookPath("sh"); err == nil {
			return exec.CommandContext(ctx, sh, "-c", command)
		}
		return exec.CommandContext(ctx, "cmd", "/C", command)
	}
	return exec.CommandContext(ctx, "/bin/sh", "-c", command)
}
