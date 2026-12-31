package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/locate"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	locateBatch      = 200
	locateBatchDelay = 60 * time.Millisecond
	locateMaxHits    = 10000
)

func newLocation(seen map[string]bool, hit locate.Hit) bool {
	if len(seen) > locateMaxHits {
		return false
	}
	key := hit.Key()
	if seen[key] {
		return false
	}
	seen[key] = true
	return len(seen) <= locateMaxHits
}

func newLocateCommand() *cobra.Command {
	var sessionName string
	cmd := &cobra.Command{
		Use:   "locate [-- COMMAND...]",
		Short: "Pick a file:line location from the output of a command",
		Args:  cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, args []string) error {
			return runLocate(sessionName, args)
		},
	}
	addSessionFlag(cmd, &sessionName, "Session whose client shows the picker (default: this pane's, else the most recently active)")
	return cmd
}

func runLocate(sessionName string, argv []string) error {
	if len(argv) == 0 && term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("give a command after --, such as tuios locate -- rg -n TODO, or pipe output into tuios locate")
	}
	if err := requireDaemon(); err != nil {
		return err
	}
	client := session.NewClient(&session.ClientConfig{Version: version})
	if err := client.Connect(); err != nil {
		return explainDialError(err)
	}
	defer func() { _ = client.Close() }()

	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	title := "the piped output"
	if len(argv) > 0 {
		title = strings.Join(argv, " ")
	}
	id := uuid.New().String()
	opened, err := locateCall(client, sessionName, "open", id, dir, title)
	if err != nil {
		return err
	}
	if sessionName == "" {
		sessionName, _ = opened["session"].(string)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var src io.Reader = os.Stdin
	var cmd *exec.Cmd
	if len(argv) > 0 {
		cmd = exec.CommandContext(ctx, argv[0], argv[1:]...)
		pr, pw, err := os.Pipe()
		if err != nil {
			return err
		}
		defer func() { _ = pr.Close() }()
		cmd.Stdout, cmd.Stderr = pw, pw
		if err := cmd.Start(); err != nil {
			_ = pw.Close()
			_, _ = locateCall(client, sessionName, "end", id, "did not start")
			return errfmt.Errorf("the command did not start: %w", err)
		}
		_ = pw.Close()
		src = pr
	}

	hits := make(chan locate.Hit, locateBatch)
	readDone := make(chan error, 1)
	go func() { readDone <- readLocations(src, os.Stdout, hits) }()
	var deliveryErr error
	closed := false
	var pending []locate.Hit
	var flush <-chan time.Time
	send := func() bool {
		if len(pending) == 0 || closed {
			pending = pending[:0]
			return !closed
		}
		b, _ := jsonx.Marshal(pending)
		pending = pending[:0]
		data, err := locateCall(client, sessionName, "add", id, string(b))
		if err != nil {
			deliveryErr = err
		}
		if err != nil || data["open"] != true || data["full"] == true {
			closed = true
		}
		return !closed
	}
	seen := make(map[string]bool)
	for done := false; !done; {
		select {
		case h, ok := <-hits:
			if !ok {
				done = true
				break
			}
			if closed || !newLocation(seen, h) {
				continue
			}
			pending = append(pending, h)
			if len(pending) >= locateBatch {
				if !send() {
					cancel()
				}
				flush = nil
			} else if flush == nil {
				flush = time.After(locateBatchDelay)
			}
		case <-flush:
			flush = nil
			if !send() {
				cancel()
			}
		}
	}
	send()
	exit := ""
	if len(seen) > locateMaxHits {
		exit = "more locations omitted"
	}
	if cmd != nil {
		var ee *exec.ExitError
		if err := cmd.Wait(); errors.As(err, &ee) && !closed {
			if exit != "" {
				exit += ", "
			}
			exit += "exit " + strconv.Itoa(ee.ExitCode())
		}
	}
	if !closed {
		_, deliveryErr = locateCall(client, sessionName, "end", id, exit)
	}
	return errors.Join(<-readDone, deliveryErr)
}

func readLocations(r io.Reader, echo io.Writer, out chan<- locate.Hit) error {
	defer close(out)
	br := bufio.NewReaderSize(r, 32<<10)
	var p locate.Parser
	var outputErr error
	skip := false
	for {
		line, err := br.ReadSlice('\n')
		if len(line) > 0 {
			if outputErr == nil {
				n, writeErr := echo.Write(line)
				if writeErr == nil && n != len(line) {
					writeErr = io.ErrShortWrite
				}
				if writeErr != nil {
					outputErr = errfmt.Errorf("cannot write the command output. Check the output file or pipe. %w", writeErr)
				}
			}
			if !skip && len(line) <= locate.MaxLine {
				if h, ok := p.Feed(string(line)); ok {
					out <- h
				}
			}
		}
		skip = err == bufio.ErrBufferFull
		if err != nil && !skip {
			if err == io.EOF {
				return outputErr
			}
			return errors.Join(outputErr, errfmt.Errorf("cannot read the command output. Check the input pipe. %w", err))
		}
	}
}

func locateCall(client *session.Client, sessionName string, args ...string) (map[string]any, error) {
	result, err := clientCall(client, sessionName, "Locate", args...)
	if err != nil {
		return nil, err
	}
	if !result.Success {
		return nil, errfmt.Errorf("the picker command failed. Check the attached session. %s", result.Message)
	}
	return result.Data, nil
}

func clientCall(client *session.Client, sessionName, command string, args ...string) (*session.CommandResultPayload, error) {
	requestID := uuid.New().String()
	msg, err := session.NewMessage(session.MsgExecuteCommand, &session.ExecuteCommandPayload{
		SessionName: sessionName,
		CommandType: command,
		Args:        args,
		RequestID:   requestID,
	})
	if err != nil {
		return nil, err
	}
	resp, err := client.SendControlMessage(msg)
	if err != nil {
		return nil, errfmt.Errorf("tuios can not reach the daemon: %w", err)
	}
	if resp.Type != session.MsgCommandResult {
		return nil, errfmt.Errorf("the daemon sent an unexpected reply (%v)", resp.Type)
	}
	var result session.CommandResultPayload
	if err := resp.ParsePayload(&result); err != nil {
		return nil, err
	}
	return &result, nil
}
