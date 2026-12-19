package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/watchtask"
)

type watchTaskFlags struct {
	patterns []string
	cwd      string
	noWatch  bool
	here     bool
	session  string
}

func addWatchTask(cmd *cobra.Command) {
	var f watchTaskFlags
	cmd.Use = "task [NAME [-- COMMAND...]]"
	cmd.Long += `

Watch tasks: 'tuios task NAME -- COMMAND' opens a pane named NAME that runs
COMMAND. The task runs again when a file under its folder changes. Git ignored
files and the .git folder do not count. --on picks the files, such as
--on '**/*.go'. A burst of changes runs the task once. ctrl+r in the pane runs
it again. ctrl+c stops the run, and a second ctrl+c closes the task. Minimize
the pane to keep it in the dock: the dock item shows whether the last run
passed or failed, with its exit code.

'tuios task NAME' with no command runs the [[tasks.watch]] entry called NAME
from the config. A NAME that is also a subcommand, such as add or ls, runs the
subcommand.`
	cmd.Example += `

  # Run the tests again on every save of a Go file
  tuios task tests --on '**/*.go' -- go test ./...

  # Run the [[tasks.watch]] entry called build
  tuios task build`
	cmd.Args = cobra.ArbitraryArgs
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 0 {
			return c.Help()
		}
		return runWatchTask(c, args, f)
	}
	cmd.Flags().StringArrayVar(&f.patterns, "on", nil, "A pattern of the files that run the task again, such as '**/*.go'. Repeat it for more (default: every file git does not ignore)")
	cmd.Flags().StringVar(&f.cwd, "cwd", "", "The folder the task runs in and watches (default: this folder)")
	cmd.Flags().BoolVar(&f.noWatch, "no-watch", false, "Do not watch files. The task runs once and on ctrl+r")
	cmd.Flags().BoolVar(&f.here, "here", false, "Run the task in this terminal, not in a new pane")
	addSessionFlag(cmd, &f.session, "Session of the new pane (default: this pane's, else the most recently active)")
}

func runWatchTask(c *cobra.Command, args []string, f watchTaskFlags) error {
	name := args[0]
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\x00\n\r") {
		return errors.New("give the task a name, such as: tuios task tests -- make test")
	}
	var argv []string
	if dash := c.ArgsLenAtDash(); dash >= 0 {
		if dash != 1 {
			return errors.New("put the task name before --, such as: tuios task tests -- make test")
		}
		argv = args[1:]
	} else if len(args) > 1 {
		argv = args[1:]
	}
	if len(argv) == 0 {
		t, err := configWatchTask(name)
		if err != nil {
			return err
		}
		argv = []string{t.Cmd}
		if len(f.patterns) == 0 {
			f.patterns = t.Watch
		}
		if f.cwd == "" {
			f.cwd = expandHome(t.Cwd)
		}
	}
	dir, err := taskDir(f.cwd)
	if err != nil {
		return err
	}
	if f.here || os.Getenv(envvars.PaneID) == "" {
		return watchtask.Run(context.Background(), watchtask.Options{Name: name, Argv: argv, Dir: dir, Patterns: f.patterns, NoWatch: f.noWatch}, os.Stdin, os.Stdout)
	}
	self, err := os.Executable()
	if err != nil {
		self = "tuios"
	}
	command := []string{self, "task", name, "--here", "--cwd", dir}
	for _, p := range f.patterns {
		command = append(command, "--on", p)
	}
	if f.noWatch {
		command = append(command, "--no-watch")
	}
	command = append(command, "--")
	command = append(command, argv...)
	return runNewWindow(newWindowOptions{session: f.session, name: name, cwd: dir, focus: false, command: command})
}

func configWatchTask(name string) (config.WatchTask, error) {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return config.WatchTask{}, errfmt.Errorf("tuios can not read the config: %w", err)
	}
	t, ok := cfg.Tasks.WatchTaskNamed(name)
	if !ok || strings.TrimSpace(t.Cmd) == "" {
		return config.WatchTask{}, errfmt.Errorf("the config has no [[tasks.watch]] entry called %q. Add one, or give the command after --: tuios task %s -- COMMAND", name, name)
	}
	return t, nil
}

func taskDir(dir string) (string, error) {
	if dir == "" {
		return os.Getwd()
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return "", errfmt.Errorf("the folder %s does not exist", abs)
	}
	return abs, nil
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~"); ok && (rest == "" || rest[0] == '/') {
		if home, err := os.UserHomeDir(); err == nil {
			return home + rest
		}
	}
	return p
}
