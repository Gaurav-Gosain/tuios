package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/ui"
	"tuios.dev/ui/cli/term"
	"tuios.dev/ui/kit"
)

const spinKeep = 1 << 20

func runSpin(args []string, sio IO) int {
	fs := newFlags("spin", "spin [FLAGS] -- COMMAND [ARGS...]",
		"Run a command and show a spinner until it ends. The exit status is the\n"+
			"command's. The command's output shows when it fails, or always with\n"+
			"--show-output. Press ctrl+c to stop the command.", sio)
	title := fs.String("title", "", "the text next to the spinner (default: the command)")
	show := fs.Bool("show-output", false, "print the command's output when it ends")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	argv := fs.Args()
	if len(argv) == 0 {
		fmt.Fprintln(sio.Err, "kit spin: give a command after --, such as: kit spin -- make test")
		return Usage
	}
	if *title == "" {
		*title = strings.Join(argv, " ")
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	cmd := spinCommand(ctx, argv)
	if !term.IsTerminal(sio.In) {
		cmd.Stdin = sio.In
	}
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out

	host, err := term.Open(term.Options{Height: 1, Theme: themer(*fs.accent)})
	if err != nil {
		cmd.Stdout, cmd.Stderr = sio.Out, sio.Err
		return exitOf(cmd.Run())
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		host.Close()
		fmt.Fprintf(sio.Err, "kit spin: %v\n", err)
		return 127
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
		host.Send(ui.Event{Kind: ui.KeyEvent, Key: "kit.done"})
	}()
	stopped := false
	hostErr := host.Run(func(f *ui.Frame) {
		f.FillSlot(f.Rect(), ui.Surface, 0)
		kit.Spinner(f, 1, 0, start, ui.Accent)
		x := 3 + f.TextCut(3, 0, *title, f.Style(ui.TextInk, 0), f.Buf.W-12)
		secs := int(f.Now.Sub(start) / time.Second)
		f.Text(x+2, 0, strconv.Itoa(secs)+"s", f.Style(ui.TextFaint, 0), 8)
		f.Wake(start.Add(time.Duration(secs+1) * time.Second))
	}, func(ev ui.Event) bool {
		switch {
		case ev.Is("kit.done"):
			return true
		case ev.Is("ctrl+c"):
			stopped = true
			stop()
		}
		return false
	})
	host.Close()
	code := spinExit(done, stop, stopped || hostErr != nil)
	if *show || code != 0 {
		_, _ = sio.Out.Write(out.Bytes())
	}
	return code
}

func spinCommand(ctx context.Context, argv []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func spinExit(done <-chan error, stop context.CancelFunc, stopped bool) int {
	if stopped {
		stop()
		<-done
		return Cancel
	}
	return exitOf(<-done)
}

func exitOf(err error) int {
	var ee *exec.ExitError
	switch {
	case err == nil:
		return OK
	case errors.As(err, &ee):
		return ee.ExitCode()
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return 127
	}
	return 1
}

type tail struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	truncated bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	t.truncated = t.truncated || t.buf.Len() > spinKeep
	if n := t.buf.Len(); n > 2*spinKeep {
		t.buf.Next(n - spinKeep)
	}
	return len(p), nil
}

func (t *tail) Bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf.Bytes()
	if len(b) > spinKeep {
		b = b[len(b)-spinKeep:]
	}
	return b
}
