package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/config"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) copyPipeKey(k string) bool {
	cm := a.cm
	if cm == nil || cm.visual == visualNone {
		return false
	}
	for _, p := range a.tk.copyPipes {
		if config.CanonicalKey(p.Key) != config.CanonicalKey(k) {
			continue
		}
		text := cm.selected()
		cm.visual = visualNone
		a.pipeSelection(text, p.Command, p.Label())
		if p.Cancel {
			a.closeCopyMode()
		}
		return true
	}
	return false
}

func (a *App) pipeSelection(text, command, label string) {
	if text == "" {
		return
	}
	if a.cm != nil {
		a.cm.message = locales.CopyPipeRunning(label)
	}
	dir, _ := os.UserHomeDir()
	go func() {
		out, err := runCopyPipe(command, dir, text)
		a.update(func() {
			a.addBuffer(text)
			switch {
			case err != nil:
				a.copyText = text
				a.copyNote = locales.CopyPipeFailed(copyPipeFailure(label, err))
			case out == "":
				a.toast(locales.CopyPipeNoOutput(label))
			default:
				a.copyText = out
				a.copyNote = locales.CopyPipeCopied(strconv.Itoa(utf8.RuneCountInString(out)), label)
			}
			if a.cm != nil {
				a.cm.message = ""
			}
		})
	}()
}

const (
	copyPipeTimeout   = 10 * time.Second
	copyPipeMaxOutput = 16 << 20
)

var (
	errCopyPipeTimeout  = errors.New("timeout")
	errCopyPipeTooLarge = errors.New("output too large")
)

type copyPipeExit struct {
	code   int
	stderr string
}

func (e *copyPipeExit) Error() string { return "exit code " + strconv.Itoa(e.code) }

type cappedOut struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (b *cappedOut) Write(p []byte) (int, error) {
	n := len(p)
	if room := b.max - b.buf.Len(); room < n {
		b.over = true
		p = p[:max(room, 0)]
	}
	b.buf.Write(p)
	return n, nil
}

func runCopyPipe(command, dir, input string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), copyPipeTimeout)
	defer cancel()
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/C"
	}
	cmd := childproc.CommandContext(ctx, shell, flag, command)
	childproc.OwnGroup(cmd)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, os.Environ(), strings.NewReader(input)
	stdout, stderr := &cappedOut{max: copyPipeMaxOutput}, &cappedOut{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return "", errCopyPipeTimeout
	case stdout.over:
		return "", errCopyPipeTooLarge
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		line, _, _ := strings.Cut(strings.TrimSpace(stderr.buf.String()), "\n")
		return "", &copyPipeExit{code: exit.ExitCode(), stderr: strings.TrimSpace(line)}
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", err
	}
	out := stdout.buf.String()
	if strings.HasSuffix(input, "\n") {
		return out, nil
	}
	if s, ok := strings.CutSuffix(out, "\r\n"); ok {
		return s, nil
	}
	return strings.TrimSuffix(out, "\n"), nil
}

func copyPipeFailure(label string, err error) string {
	var exit *copyPipeExit
	switch {
	case errors.Is(err, errCopyPipeTimeout):
		return locales.CopyPipeTimedOut(label, strconv.Itoa(int(copyPipeTimeout/time.Second)))
	case errors.Is(err, errCopyPipeTooLarge):
		return locales.CopyPipeTooLarge(label)
	case errors.As(err, &exit) && exit.stderr != "":
		return locales.CopyPipeExitDetail(label, strconv.Itoa(exit.code), strings.TrimSuffix(exit.stderr, "."))
	case errors.As(err, &exit):
		return locales.CopyPipeExit(label, strconv.Itoa(exit.code))
	default:
		return locales.CopyPipeNoStart(label, err.Error())
	}
}
