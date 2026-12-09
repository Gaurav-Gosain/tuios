package session

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/guestenv"
)

const (
	execDefaultTimeout = 30 * time.Second
	execMaxTimeout     = time.Hour
	execMaxLine        = 16 << 10
	execMaxOutput      = 1 << 20
	execMaxRunning     = 8
	execWaitDelay      = 2 * time.Second
)

func execVerbs() map[string]verbEntry {
	return map[string]verbEntry{
		"exec": {
			scope: scopeDeny,
			link:  needOpen,
			params: []verbParam{
				{Name: "line", Type: "string", Required: true},
				{Name: "cwd", Type: "string"},
				{Name: "timeout_ms", Type: "int"},
			},
			returns: []verbParam{
				{Name: "stdout", Type: "bytes"},
				{Name: "stderr", Type: "bytes"},
				{Name: "stdout_dropped", Type: "int"},
				{Name: "stderr_dropped", Type: "int"},
				{Name: "exit", Type: "int"},
				{Name: "signal", Type: "string"},
				{Name: "signal_number", Type: "int"},
				{Name: "timed_out", Type: "bool"},
				{Name: "duration_ms", Type: "int"},
			},
			handler: (*Daemon).verbExec,
		},
	}
}

type execResult struct {
	Stdout        []byte `json:"stdout"`
	Stderr        []byte `json:"stderr"`
	StdoutDropped int64  `json:"stdout_dropped,omitempty"`
	StderrDropped int64  `json:"stderr_dropped,omitempty"`
	Exit          *int   `json:"exit,omitempty"`
	Signal        string `json:"signal,omitempty"`
	SignalNumber  int    `json:"signal_number,omitempty"`
	TimedOut      bool   `json:"timed_out,omitempty"`
	DurationMS    int64  `json:"duration_ms"`
}

func (d *Daemon) verbExec(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Line      string `json:"line"`
		Cwd       string `json:"cwd"`
		TimeoutMS int64  `json:"timeout_ms"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Line == "" {
		return nil, invalidParam("line", "line is required: the command line to run")
	}
	if len(p.Line) > execMaxLine {
		return nil, invalidParam("line", "line is longer than "+strconv.Itoa(execMaxLine)+" bytes. Put a long script in a file and run the file")
	}
	timeout := d.execTimeout
	if p.TimeoutMS < 0 {
		return nil, invalidParam("timeout_ms", "timeout_ms is milliseconds and cannot be negative")
	}
	if p.TimeoutMS > 0 {
		timeout = min(time.Duration(p.TimeoutMS)*time.Millisecond, execMaxTimeout)
	}
	dir := p.Cwd
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	if dir != "" {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return nil, invalidParam("cwd", "cwd is not a directory on this machine: "+echoName(p.Cwd))
		}
	}
	if d.execRunning.Add(1) > execMaxRunning {
		d.execRunning.Add(-1)
		return nil, newVerbError(ErrVerbBusy, strconv.Itoa(execMaxRunning)+" commands run on this machine now, the most at once. Try again when one ends")
	}
	defer d.execRunning.Add(-1)

	ctx, cancel := context.WithCancel(d.ctx)
	defer cancel()
	gone, stopGone := askCancel(cs)
	defer stopGone()
	go func() {
		select {
		case <-gone:
			cancel()
		case <-ctx.Done():
		}
	}()
	res := d.runExecLine(ctx, p.Line, dir, timeout)

	who := "this machine"
	if cs.viaLink {
		who = "machine " + echoName(cs.linkPeer)
	}
	end := "exit " + strconv.Itoa(intOr(res.Exit, -1))
	if res.Signal != "" {
		end = "signal " + res.Signal
	}
	log.Printf("exec from %s in %s: %q, %s after %dms", who, dir, p.Line, end, res.DurationMS)
	return res, nil
}

func (d *Daemon) runExecLine(ctx context.Context, line, dir string, timeout time.Duration) execResult {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = childproc.CommandContext(rctx, "cmd.exe", "/c", line)
	} else {
		cmd = childproc.CommandContext(rctx, "/bin/sh", "-c", line)
	}
	cmd.Dir = dir
	cmd.Env = guestenv.DaemonChild()
	childproc.OwnGroup(cmd)
	cmd.WaitDelay = execWaitDelay
	stdout, stderr := &execTail{max: execMaxOutput}, &execTail{max: execMaxOutput}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	start := time.Now()
	err := d.startExecGroup(cmd)
	if err == nil {
		err = cmd.Wait()
		childproc.KillGroup(cmd)
		d.forgetExecGroup(cmd.Process.Pid)
	}
	res := execResult{
		Stdout: stdout.bytes(), Stderr: stderr.bytes(),
		StdoutDropped: stdout.dropped, StderrDropped: stderr.dropped,
		DurationMS: time.Since(start).Milliseconds(),
	}
	var exitErr *exec.ExitError
	switch {
	case errors.Is(rctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil:
		res.TimedOut, res.Signal, res.SignalNumber = true, "killed", 9
	case ctx.Err() != nil:
		res.Signal, res.SignalNumber = "killed", 9
	case err == nil:
		code := 0
		res.Exit = &code
	case errors.As(err, &exitErr):
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			res.Signal, res.SignalNumber = ws.Signal().String(), int(ws.Signal())
			break
		}
		code := exitErr.ExitCode()
		res.Exit = &code
	default:
		res.Stderr = append(res.Stderr, []byte("tuios could not start the shell: "+err.Error()+"\n")...)
		code := 127
		res.Exit = &code
	}
	return res
}

type execTail struct {
	buf     []byte
	max     int
	dropped int64
}

func (c *execTail) Write(p []byte) (int, error) {
	c.buf = append(c.buf, p...)
	if n := len(c.buf); n > 2*c.max {
		c.dropped += int64(n - c.max)
		c.buf = append(c.buf[:0], c.buf[n-c.max:]...)
	}
	return len(p), nil
}

func (c *execTail) bytes() []byte {
	if n := len(c.buf); n > c.max {
		c.dropped += int64(n - c.max)
		c.buf = c.buf[n-c.max:]
	}
	if c.buf == nil {
		return []byte{}
	}
	return c.buf
}

func intOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}
