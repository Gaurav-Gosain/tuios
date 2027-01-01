package locate

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// MaxHits is the most locations a list holds.
const MaxHits = 10000

const lineReadMax = 64 << 10

// Feed is a command that runs and the locations it has printed.
type Feed struct {
	mu    sync.Mutex
	hits  []Hit
	done  bool
	exit  string
	full  bool
	nudge chan struct{}
}

// Run starts line in dir with the shell and reads the locations it prints.
// The command stops when ctx ends or when the feed is full.
func Run(ctx context.Context, line, dir string) *Feed {
	f := &Feed{nudge: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(ctx)
	go f.run(ctx, cancel, line, dir)
	return f
}

// More gets a value when Take has something new.
func (f *Feed) More() <-chan struct{} { return f.nudge }

// Take returns the locations since the last call. done tells that the command
// ended, exit how ("" for well), and full that it stopped at MaxHits.
func (f *Feed) Take() (hits []Hit, done bool, exit string, full bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	hits, f.hits = f.hits, nil
	return hits, f.done, f.exit, f.full
}

func (f *Feed) run(ctx context.Context, cancel context.CancelFunc, line, dir string) {
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", line)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", line)
	}
	cmd.Dir = dir
	pr, pw, err := os.Pipe()
	if err != nil {
		f.finish(err.Error(), false)
		return
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		_ = pr.Close()
		f.finish("did not start", false)
		return
	}
	full := f.read(pr, cancel)
	_ = pr.Close()
	err = cmd.Wait()
	exit := ""
	var ee *exec.ExitError
	switch {
	case full:
	case errors.As(err, &ee):
		exit = "exit " + strconv.Itoa(ee.ExitCode())
	case err != nil:
		exit = err.Error()
	}
	f.finish(exit, full)
}

func (f *Feed) read(r io.Reader, cancel context.CancelFunc) (full bool) {
	br := bufio.NewReaderSize(r, 32<<10)
	var p Parser
	count := 0
	for {
		line, err := readLine(br)
		if h, ok := p.Feed(line); ok {
			f.mu.Lock()
			f.hits = append(f.hits, h)
			f.mu.Unlock()
			f.poke()
			if count++; count >= MaxHits {
				cancel()
				return true
			}
		}
		if err != nil {
			return false
		}
	}
}

func readLine(br *bufio.Reader) (string, error) {
	var sb strings.Builder
	for {
		chunk, isPrefix, err := br.ReadLine()
		if sb.Len() < lineReadMax {
			sb.Write(chunk)
		}
		if err != nil {
			return sb.String(), err
		}
		if !isPrefix {
			return sb.String(), nil
		}
	}
}

func (f *Feed) finish(exit string, full bool) {
	f.mu.Lock()
	f.done, f.exit, f.full = true, exit, full
	f.mu.Unlock()
	f.poke()
}

func (f *Feed) poke() {
	select {
	case f.nudge <- struct{}{}:
	default:
	}
}
