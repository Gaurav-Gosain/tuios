package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

type runResult struct {
	Window     string `json:"window"`
	Cmdline    string `json:"cmdline"`
	ExitCode   *int   `json:"exit_code"`
	Output     string `json:"output"`
	Truncated  bool   `json:"truncated"`
	DurationMS int64  `json:"duration_ms"`
	CommandSeq uint64 `json:"command_seq"`
}

func runInPane(sessionName, windowTarget string, args []string, timeout, lines int, jsonOutput bool) error {
	if strings.TrimSpace(strings.Join(args, "")) == "" {
		return errors.New("run needs a command line, e.g. tuios run -w build -- go test ./...") //nolint:staticcheck // ST1005: the string ends in the ./... package pattern, not a full stop
	}
	t, err := dialTarget(sessionName, windowTarget)
	if err != nil {
		return err
	}
	defer t.Close()

	params := map[string]any{
		"session": sessionName,
		"window":  windowTarget,
	}
	if len(args) == 1 {
		params["command"] = args[0]
	} else {
		params["args"] = args
	}
	if timeout > 0 {
		params["timeout"] = timeout
	}
	if lines > 0 {
		params["lines"] = lines
	}
	wait := time.Duration(timeout) * time.Millisecond
	if timeout <= 0 {
		wait = 30 * time.Second
	}
	raw, err := t.client.CallWithTimeout("run", t.params(params), wait+15*time.Second)
	if err != nil {
		return reportVerbError(t.explain("run", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, jsonOutput)
	}
	return printRunResult(os.Stdout, os.Stderr, raw)
}

func runLine(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	words := make([]string, len(args))
	for i, a := range args {
		words[i] = shellWord(a)
	}
	return strings.Join(words, " ")
}

func shellWord(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return !plainShellRune(r) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func plainShellRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("-_./:=+,@%^", r)
}

func printRunResult(out, errs io.Writer, raw json.RawMessage) error {
	var res runResult
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if res.Output != "" {
		fmt.Fprintln(out, res.Output)
	}
	if res.Truncated {
		fmt.Fprintln(errs, "tuios: the output was cut. The lines above are its end")
	}
	if res.ExitCode == nil {
		fmt.Fprintln(errs, "tuios: the shell reported no exit status for this command")
		return &statusError{code: 1}
	}
	if *res.ExitCode != 0 {
		return &statusError{code: *res.ExitCode}
	}
	return nil
}

func newRunCommand() *cobra.Command {
	var sessionName, windowTarget, host, cwd string
	var timeout, lines int
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "run -- <command line>",
		Short: "Run a command at a pane's shell prompt and exit with its status",
		Long: `Type one command line at a pane's shell prompt, wait for it to finish, print
what it printed, and exit with its exit status.

It reads where the command starts and ends from the shell's own OSC 133 marks.
fish 4 and newer send them by themselves. zsh, and bash 4.4 or newer, need a
few lines in their startup file. 'tuios doctor shell' prints those lines for
your shell. A pane whose shell sends no marks is refused with
no_shell_integration, and nothing is typed.

From inside a pane, -w is required. Without it the command would go to the
pane the person has in focus.

It types only at a prompt. A pane already running a command is refused with
not_at_prompt, and nothing is typed. A pane where a program other than the
shell holds the terminal is refused the same way. One word after -- is the
command line as written: put a whole line with pipes, ; or && in quotes.
Several words are quoted one by one for the shell at the prompt, so each word
reaches the command as one argument. A word that shell cannot take safely is
refused, and nothing is typed. For example, -- sh -c 'echo hi; exit 7' runs sh,
and the pane's shell stays open.

When the shell reports no exit status, run exits 1.

A timeout does not stop the command. The error names the wait-for command that
picks it up where run left off.

With --host, the line runs on that linked machine instead, with no pane: its
daemon runs it under sh -c, with no input, and tuios prints what it wrote to
stdout and stderr on its own stdout and stderr and exits with its status. The
link needs open in the host's policy, as new-window --host does. --timeout
stops the command and everything it started, and tuios exits 124. A command
stopped by a signal exits 128 plus the signal's number. Each stream keeps its
last 1 MiB. --cwd sets the folder on that machine (default: its home).`,
		Example: `  # Run the tests in the build pane and use the status
  tuios run -w build --timeout 600000 -- go test ./... && echo passed

  # Only the last 40 lines of a long build
  tuios run -w build --lines 40 -- make

  # The whole result, with the exit code and how long it took
  tuios run -w build --json -- make lint

  # One command on the linked machine build, no pane
  tuios run --host build -- uname -a

  # The fonts a linked machine has, with a longer limit
  tuios run --host build --timeout 60000 -- fc-list : family`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if host != "" {
				if sessionName != "" || windowTarget != "" {
					return errors.New("--host runs the command with no pane, so it takes no -s or -w")
				}
				return runLineOnHost(host, cwd, args, timeout, lines, jsonOutput)
			}
			if cwd != "" {
				return errors.New("--cwd is for --host. A pane runs the command in its shell's folder")
			}
			return runInPane(sessionName, windowTarget, args, timeout, lines, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &windowTarget)
	cmd.Flags().IntVar(&timeout, "timeout", 0, "Milliseconds to wait for the command (default: 30000)")
	cmd.Flags().IntVar(&lines, "lines", 0, "Keep only the last N lines of the output (0 keeps all)")
	addJSONFlag(cmd, &jsonOutput)
	cmd.Flags().StringVar(&host, "host", "", "Run on this linked machine, with no pane")
	cmd.Flags().StringVar(&cwd, "cwd", "", "With --host: the folder to run in on that machine (default: its home)")
	_ = cmd.RegisterFlagCompletionFunc("host", completeConfiguredHosts)
	return cmd
}
