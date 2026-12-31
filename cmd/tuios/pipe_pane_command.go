package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/spf13/cobra"
)

const pipePanePrivacyNote = `A pane log holds everything the pane prints while it runs: a token a command
echoed, a file that was shown. Nothing is logged unless you ask. The files are
made readable by you only. The keys typed into the pane are not logged, but a
terminal that echoes them prints them, and that output is logged.`

func newPipePaneCommand() *cobra.Command {
	var sessionName, window, file, maxSize string
	var keep int
	var log, input, output, toggle, list, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "pipe-pane [command]",
		Short: "Log a pane to a file, or pipe its output to a command",
		Long: `Send the raw bytes a pane prints to a file or to a shell command, as tmux
pipe-pane does. The daemon does the work, so the log goes on after the
command returns and after every client detaches.

  -f FILE     log to FILE. An existing file is appended to.
  --log       log to a new file in the folder daemon.pane_log_dir names
  COMMAND     pipe to a shell command that runs in the pane's folder

A log file has a size cap (--max-size, default daemon.pane_log_max_mb). A
full file moves to FILE.1, the older files move up by one, and the oldest past
--keep (default daemon.pane_log_keep) is deleted. Read the files oldest first
to get the output in order.

With no file, --log or command, pipe-pane stops the pane's pipe. A pane has one
pipe: a new one replaces it. With -o, a pane that has a pipe gets it stopped
and no new one, so one key can turn a log on and off. The pane title shows
[log] while a pipe runs.

` + pipePanePrivacyNote,
		Args: cobra.MatchAll(cobra.MaximumNArgs(1), func(cmd *cobra.Command, args []string) error {
			flags := cmd.Flags()
			if flags.Changed("file") && file == "" {
				return errfmt.Errorf("the log file name is empty. Give a file name after -f")
			}
			if len(args) > 0 && args[0] == "" {
				return errfmt.Errorf("the pipe command is empty. Give a command or omit the argument to stop the pipe")
			}
			if flags.Changed("max-size") || flags.Changed("keep") {
				if list || len(args) != 0 || (file == "" && !log) {
					return errfmt.Errorf("--max-size and --keep require a log file. Use -f or --log")
				}
				if flags.Changed("keep") && (keep < 1 || keep > 20) {
					return errfmt.Errorf("invalid --keep value. Give a number from 1 to 20")
				}
				if flags.Changed("max-size") && maxSize == "" {
					return errfmt.Errorf("the log size is empty. Give a size such as 8MiB")
				}
			}
			return nil
		}),
		RunE: func(_ *cobra.Command, args []string) error {
			if list {
				if len(args) > 0 || file != "" || log {
					return errfmt.Errorf("--list takes no file, --log or command")
				}
				return runPipePaneList(jsonOutput)
			}
			command := ""
			if len(args) == 1 {
				command = args[0]
			}
			return runPipePane(sessionName, window, file, command, maxSize, keep, log, input, output, toggle, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window, "Target window by name or ID (default: the focused pane)")
	cmd.Flags().StringVarP(&file, "file", "f", "", "Log to this file")
	cmd.Flags().BoolVar(&log, "log", false, "Log to a new file in the default folder (daemon.pane_log_dir)")
	cmd.Flags().BoolVarP(&input, "input", "I", false, "Type what the command prints into the pane")
	cmd.Flags().BoolVarP(&output, "output", "O", false, "Send the pane's output to the command (the default)")
	cmd.Flags().BoolVarP(&toggle, "toggle", "o", false, "Stop the pipe the pane has and start none")
	cmd.Flags().StringVar(&maxSize, "max-size", "", "The size of one log file, such as 8MiB (default daemon.pane_log_max_mb)")
	cmd.Flags().IntVar(&keep, "keep", 0, "How many full log files to keep, 1 to 20 (default daemon.pane_log_keep)")
	cmd.Flags().BoolVar(&list, "list", false, "List the pipes that run")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runPipePane(sessionName, window, file, command, maxSize string, keep int, log, input, output, toggle, jsonOutput bool) error {
	forms := 0
	for _, set := range []bool{file != "", log, command != ""} {
		if set {
			forms++
		}
	}
	if forms > 1 {
		return errfmt.Errorf("give one of -f, --log or a command")
	}
	if command == "" && (input || output) {
		return errfmt.Errorf("-I and -O apply to a command only")
	}
	maxBytes, err := parseRecordSize(maxSize)
	if err != nil {
		return err
	}
	sessionName = paneSessionOr(sessionName)
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return err
	}
	defer t.Close()
	if forms == 0 {
		raw, err := t.client.Call("stop-pipe-pane", t.params(map[string]any{"window": nil}))
		if verbCode(err, "no_pipe") {
			if jsonOutput {
				fmt.Println(`{"type":"no_pipe"}`)
				return nil
			}
			fmt.Println("The pane has no pipe. Nothing changed.")
			return nil
		}
		if err != nil {
			return reportVerbError(t.explain("stop-pipe-pane", err), jsonOutput)
		}
		return printPipeResult(t, raw, jsonOutput)
	}
	params := map[string]any{"window": nil}
	switch {
	case file != "":
		if !filepath.IsAbs(file) && file != "~" && !strings.HasPrefix(file, "~/") {
			if t.host != "" {
				return errfmt.Errorf("-f %q is on %s, so give an absolute path or one that starts with ~", file, t.host)
			}
			if file, err = filepath.Abs(file); err != nil {
				return err
			}
		}
		params["out"] = file
	case log:
		params["log"] = true
	default:
		params["command"] = command
		params["input"], params["output"] = input, output
	}
	if toggle {
		params["toggle"] = true
	}
	if maxBytes > 0 {
		params["max_bytes"] = maxBytes
	}
	if keep != 0 {
		params["keep"] = keep
	}
	raw, err := t.client.Call("pipe-pane", t.params(params))
	if err != nil {
		return reportVerbError(t.explain("pipe-pane", err), jsonOutput)
	}
	return printPipeResult(t, raw, jsonOutput)
}

type pipeResult struct {
	Type     string `json:"type"`
	Window   string `json:"window"`
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Command  string `json:"command"`
	MaxBytes int64  `json:"max_bytes"`
	Keep     int    `json:"keep"`
	Bytes    int64  `json:"bytes"`
	Reason   string `json:"reason"`
}

func (r pipeResult) target() string {
	if r.Kind == "file" {
		return r.Path
	}
	return "the command " + r.Command
}

func printPipeResult(t *verbTarget, raw []byte, jsonOutput bool) error {
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	var res pipeResult
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return err
	}
	if res.Type == "pipe_open" {
		if res.Kind == "file" {
			fmt.Printf("Logging pane %s to %s (files of %d bytes, %d kept).\n", res.Window, res.Path, res.MaxBytes, res.Keep)
			return nil
		}
		fmt.Printf("Piping pane %s to %s.\n", res.Window, res.target())
		return nil
	}
	fmt.Printf("Stopped the pipe of pane %s to %s: %d bytes (%s).\n", res.Window, res.target(), res.Bytes, res.Reason)
	return nil
}

func runPipePaneList(jsonOutput bool) error {
	c, err := dialVerb()
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	raw, err := c.Call("list-pipe-panes", map[string]any{})
	if err != nil {
		return reportVerbError(explainVerbError("list-pipe-panes", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResult(raw, true)
	}
	var res struct {
		Pipes []struct {
			pipeResult
			StartedAt string `json:"started_at"`
		} `json:"pipes"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return err
	}
	if len(res.Pipes) == 0 {
		fmt.Println("No pane has a pipe.")
		return nil
	}
	for _, p := range res.Pipes {
		fmt.Printf("%s  %s  since %s\n", p.Window, p.target(), p.StartedAt)
	}
	return nil
}
