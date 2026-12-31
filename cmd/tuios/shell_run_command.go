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
		return printRunJSON(t.result(raw))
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

const noExitStatus = "the shell reported no exit status for this command"

func printRunJSON(raw json.RawMessage) error {
	var fields map[string]any
	if err := jsonx.Unmarshal(raw, &fields); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	code, msg := 1, noExitStatus
	if n, ok := fields["exit_code"].(float64); ok {
		if n == 0 {
			return printVerbResult(raw, true)
		}
		code = int(n)
		msg = fmt.Sprintf("The command exited with status %d. Check the command output.", code)
	}
	delete(fields, "type")
	fields["success"], fields["error"] = false, msg
	outputJSON(fields)
	return &statusError{code: code}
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
		fmt.Fprintln(errs, "tuios: "+noExitStatus)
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
		Args:  cobra.ArbitraryArgs,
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
