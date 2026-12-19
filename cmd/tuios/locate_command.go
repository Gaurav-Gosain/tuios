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

func newLocateCommand() *cobra.Command {
	var sessionName string
	cmd := &cobra.Command{
		Use:   "locate [-- COMMAND...]",
		Short: "Pick a file:line location from the output of a command",
		Long: `Run a command and show the file:line locations it prints in a picker.

The picker reads the locations that grep -n, rg -n, rg --vimgrep, go vet,
go build, go test, tsc, eslint, cargo and Python tracebacks print. Rows come
in while the command runs. Type to filter the rows. The picker shows the
lines around the location under the cursor. Press enter to open the file at
that line in your editor, in a new pane. Press esc to close the picker.

The command's output also goes to this terminal. Without a command, tuios
locate reads the output of another command from a pipe.

The palette entry "Find locations from a command" asks for the command in
the picker itself.`,
		Example: `  # Find every TODO and open one
  tuios locate -- rg -n TODO

  # Pick a failing test or a vet error
  tuios locate -- go vet ./...
  tuios locate -- go test ./...

  # Read the locations from a pipe
  rg -n 'func main' | tuios locate`,
		Args: cobra.ArbitraryArgs,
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
	if _, err := locateCall(client, sessionName, "open", id, dir, title); err != nil {
		return err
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
	go readLocations(src, os.Stdout, hits)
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
		if err != nil || data["open"] != true || data["full"] == true {
			closed = true
		}
		return !closed
	}
	count := 0
	for done := false; !done; {
		select {
		case h, ok := <-hits:
			if !ok {
				done = true
				break
			}
			if closed || count >= locateMaxHits {
				continue
			}
			count++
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
	if cmd != nil {
		var ee *exec.ExitError
		if err := cmd.Wait(); errors.As(err, &ee) && !closed {
			exit = "exit " + strconv.Itoa(ee.ExitCode())
		}
	}
	if !closed {
		_, _ = locateCall(client, sessionName, "end", id, exit)
	}
	return nil
}

func readLocations(r io.Reader, echo io.Writer, out chan<- locate.Hit) {
	defer close(out)
	br := bufio.NewReaderSize(r, 32<<10)
	var p locate.Parser
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			_, _ = io.WriteString(echo, line)
			if h, ok := p.Feed(line); ok {
				out <- h
			}
		}
		if err != nil {
			return
		}
	}
}

func locateCall(client *session.Client, sessionName string, args ...string) (map[string]any, error) {
	requestID := uuid.New().String()
	msg, err := session.NewMessage(session.MsgExecuteCommand, &session.ExecuteCommandPayload{
		SessionName: sessionName,
		CommandType: "Locate",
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
	if !result.Success {
		return nil, errfmt.Errorf("the picker did not open: %s", result.Message)
	}
	return result.Data, nil
}
