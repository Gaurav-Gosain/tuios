package watchtask

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"tuios.dev/progstatus"
)

// Options is one task.
type Options struct {
	// Name is the task's name, shown in its header and on its dock item.
	Name string
	// Argv is the command. A single element with a space in it is a shell
	// line, run with sh -c.
	Argv []string
	// Dir is the folder the command runs in and the root of the watch.
	Dir string
	// Patterns pick the files that run the task again. None watches every
	// file git does not ignore.
	Patterns []string
	// NoWatch turns the watch off: the task runs once and on ctrl+r.
	NoWatch bool
}

const stopGrace = 2 * time.Second

const (
	keyRerun = 0x12
	keyStop  = 0x03
)

// Run runs the task in the terminal on stdin and stdout until the person
// closes it or ctx ends.
func Run(ctx context.Context, o Options, stdin *os.File, stdout io.Writer) error {
	if len(o.Argv) == 0 {
		return errors.New("the task has no command")
	}
	if o.Dir == "" {
		o.Dir, _ = os.Getwd()
	}
	restore := keysMode(stdin)
	defer restore()

	keys := make(chan byte, 8)
	go readKeys(stdin, keys)

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigs)

	var changed <-chan struct{}
	watching := ""
	if !o.NoWatch {
		w, err := watchTree(o.Dir, o.Patterns)
		if err != nil {
			fmt.Fprintf(stdout, "tuios can not watch the files: %v. Press ctrl+r to run the task again.\r\n", err)
		} else {
			defer w.close()
			changed = w.changed
			watching = watchWords(o.Patterns)
		}
	}

	t := &task{o: o, out: stdout, watching: watching}
	defer t.report(progstatus.Report{State: progstatus.Clear})
	t.start()
	for {
		select {
		case <-ctx.Done():
			t.stop()
			return nil
		case <-sigs:
			t.stop()
			return nil
		case k, ok := <-keys:
			if !ok {
				keys = nil
				continue
			}
			switch k {
			case keyRerun:
				t.restart()
			case keyStop:
				if t.cmd == nil {
					return nil
				}
				t.stopped = true
				t.stop()
			}
		case <-changed:
			t.restart()
		case err := <-t.exited:
			t.finish(err)
			if t.again {
				t.again = false
				t.start()
			}
		}
	}
}

type task struct {
	o        Options
	out      io.Writer
	watching string
	runs     int
	cmd      *exec.Cmd
	exited   chan error
	began    time.Time
	again    bool
	stopped  bool
}

func (t *task) start() {
	t.runs++
	t.stopped = false
	fmt.Fprint(t.out, "\x1b[H\x1b[2J")
	meta := fmt.Sprintf("run %d · %s · ", t.runs, time.Now().Format("15:04:05"))
	line := strings.Join(t.o.Argv, " ")
	fmt.Fprintf(t.out, "\x1b[1m%s\x1b[0m  \x1b[2m%s%s\x1b[0m\r\n\r\n", t.o.Name, meta, line)
	cmd := t.command()
	t.report(progstatus.Report{State: progstatus.Working, Msg: "run " + fmt.Sprint(t.runs)})
	t.began = time.Now()
	if err := cmd.Start(); err != nil {
		t.cmd = nil
		t.line("\x1b[31m", fmt.Sprintf("The command did not start: %v", err))
		t.report(progstatus.Report{State: progstatus.Error, Msg: "did not start"})
		return
	}
	t.cmd = cmd
	t.exited = make(chan error, 1)
	go func() { t.exited <- cmd.Wait() }()
}

func (t *task) command() *exec.Cmd {
	argv := t.o.Argv
	if len(argv) == 1 && strings.ContainsAny(argv[0], " \t|&;<>()$`\\\"'*?") {
		argv = shellArgv(argv[0])
	}
	cmd := childproc.Command(argv[0], argv[1:]...)
	cmd.Dir = t.o.Dir
	cmd.Stdout, cmd.Stderr = t.out, t.out
	ownGroup(cmd)
	return cmd
}

func (t *task) finish(err error) {
	cmd := t.cmd
	t.cmd = nil
	if cmd == nil {
		return
	}
	took := tookWords(time.Since(t.began))
	code := 0
	if err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	fmt.Fprint(t.out, "\r\n")
	switch {
	case t.again:
		return
	case t.stopped:
		t.line("\x1b[33m", fmt.Sprintf("Stopped after %s.", took))
		t.report(progstatus.Report{State: progstatus.Idle, Msg: "stopped"})
	case code == 0:
		t.line("\x1b[32m", fmt.Sprintf("Passed in %s.", took))
		t.report(progstatus.Report{State: progstatus.Done, Msg: "exit 0"})
	default:
		t.line("\x1b[31m", fmt.Sprintf("Failed with exit code %d after %s.", code, took))
		t.report(progstatus.Report{State: progstatus.Error, Msg: fmt.Sprintf("exit %d", code)})
	}
	hint := "Press ctrl+r to run again. Press ctrl+c to close."
	if t.watching != "" {
		hint = "Watching " + t.watching + ". " + hint
	}
	fmt.Fprintf(t.out, "\x1b[2m%s\x1b[0m\r\n", hint)
}

func tookWords(d time.Duration) string {
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	return d.Round(100 * time.Millisecond).String()
}

func (t *task) line(sgr, s string) {
	fmt.Fprintf(t.out, "%s%s\x1b[0m\r\n", sgr, s)
}

func (t *task) restart() {
	if t.cmd == nil {
		t.start()
		return
	}
	t.again = true
	t.stop()
}

func (t *task) stop() {
	if t.cmd == nil || t.cmd.Process == nil {
		return
	}
	signalGroup(t.cmd, os.Interrupt)
	select {
	case err := <-t.exited:
		t.exited <- err
	case <-time.After(stopGrace):
		killGroup(t.cmd)
	}
}

func (t *task) report(r progstatus.Report) {
	r.App = App
	if r.State != progstatus.Clear {
		r.Title = t.o.Name
	}
	if r.Progress == 0 {
		r.Progress = progstatus.NoProgress
	}
	fmt.Fprint(t.out, progstatus.Sequence(r))
}

func readKeys(in *os.File, keys chan<- byte) {
	defer close(keys)
	if in == nil {
		return
	}
	buf := make([]byte, 64)
	for {
		n, err := in.Read(buf)
		for _, b := range buf[:n] {
			if b == keyRerun || b == keyStop {
				keys <- b
			}
		}
		if err != nil {
			return
		}
	}
}

func watchWords(patterns []string) string {
	if len(patterns) == 0 {
		return "every file"
	}
	return strings.Join(patterns, ", ")
}
