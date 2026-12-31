package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestWaitAnyOwnMail(t *testing.T) {
	t.Setenv(envvars.PaneID, "mine")
	t.Setenv(envvars.Session, "home")
	cmd := newWaitForCommand()
	if err := cmd.ParseFlags([]string{"-w", "other", "-s", "work", "--new", "--pattern", "done"}); err != nil {
		t.Fatal(err)
	}
	choices, err := waitChoices(cmd, []string{"mail", "window-output", "pid", "123", "file", "log", "hold-released", "quiet"})
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) != 5 || choices[0].params["window"] != "mine" || choices[0].params["session"] != "home" || choices[1].params["window"] != "other" || choices[1].params["new"] != true || choices[2].params["pid"] != 123 || choices[4].params["name"] != "quiet" {
		t.Fatal(choices)
	}
	for _, bad := range [][]string{{"mail"}, {"mail", "file"}, {"mail", "pid", "0"}, {"mail", "any"}, {"mail", "bogus"}} {
		if _, err := waitChoices(cmd, bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestWaitAnyReconnectsWithOriginalDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "marker")
	conditions := []map[string]any{{"condition": "file-changed", "path": path}, {"condition": "pid", "pid": os.Getpid()}}
	var end time.Time
	requests := make(chan int, 3)
	calls := 0
	dial := func(_ string, deadline time.Time) (*session.VerbClient, error) {
		if calls == 0 {
			end = deadline
		}
		if deadline != end {
			t.Fatal("deadline changed")
		}
		calls++
		c, s := net.Pipe()
		go func(attempt int) {
			defer s.Close()
			var req struct {
				Params struct {
					Timeout    int `json:"timeout"`
					Conditions []struct {
						After string `json:"after"`
					} `json:"conditions"`
				} `json:"params"`
			}
			if err := json.NewDecoder(s).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			if len(req.Params.Conditions) != 2 || req.Params.Conditions[0].After != "missing" || req.Params.Conditions[1].After != session.WaitPIDStamp(os.Getpid()) {
				t.Errorf("lost wait identities: %+v", req.Params.Conditions)
			}
			go func() { _, _ = io.Copy(io.Discard, s) }()
			requests <- req.Params.Timeout
			switch attempt {
			case 1:
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Error(err)
				}
				return
			case 2:
				fmt.Fprintln(s, `{"id":1,"error":{"code":"daemon_upgrading","message":"upgrade"}}`)
			default:
				fmt.Fprintln(s, `{"id":1,"result":{"condition":"pid","index":1}}`)
			}
		}(calls)
		return daemonclient.New(c, nil), nil
	}
	raw, err := waitAnyReply(conditions, 3000, dial)
	if err != nil || len(raw) == 0 || calls != 3 {
		t.Fatalf("%s %v calls=%d", raw, err, calls)
	}
	if a, b, c := <-requests, <-requests, <-requests; a <= b || b <= c {
		t.Fatalf("timeouts %d %d %d", a, b, c)
	}
}

func TestWaitAnyOlderDaemon(t *testing.T) {
	dial := func(string, time.Time) (*session.VerbClient, error) {
		c, s := net.Pipe()
		go func() {
			defer s.Close()
			var req json.RawMessage
			if err := json.NewDecoder(s).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			fmt.Fprintln(s, `{"id":1,"error":{"code":"invalid_params","message":"verb wait-for has no parameter conditions","hint":{"param":"conditions"}}}`)
		}()
		return daemonclient.New(c, nil), nil
	}
	_, err := waitAnyReply([]map[string]any{{"condition": "agent-message"}, {"condition": "pid", "pid": 123}}, 3000, dial)
	if err == nil || !strings.HasSuffix(explainVerbError("wait-for", err).Error(), "Upgrade the daemon, then try again: tuios daemon upgrade") {
		t.Fatalf("older daemon: %v", err)
	}
}

func TestWaitAnyLine(t *testing.T) {
	choices := []waitChoice{{label: "agent-state"}, {label: "file ready"}, {label: "pid 1234"}, {label: "mail"}}
	for _, tc := range []struct{ raw, want string }{
		{`{"index":0,"name":"api","window":"a1b2c3d4-extra","state":"done"}`, `agent-state pane "api" (a1b2c3d4) done`},
		{`{"index":0,"panes":[{"name":"api","window":"a","state":"done"},{"name":"web","window":"b","state":"idle"}]}`, `agent-state pane "api" (a) done, pane "web" (b) idle`},
		{`{"index":1}`, "file ready"},
		{`{"index":2}`, "pid 1234"},
		{`{"index":3,"from":"12345678","from_name":"api"}`, `mail from pane "api" (12345678)`},
	} {
		if got, err := waitAnyLine(json.RawMessage(tc.raw), choices); err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v, want %q", tc.raw, got, err, tc.want)
		}
	}
}

func TestWaitAnyTimeoutAdvice(t *testing.T) {
	err := &session.VerbCallError{Code: session.ErrVerbTimeout, Message: "The wait timed out. Check the conditions."}
	if got := explainVerbError("wait-for", err).Error(); got != "wait-for failed: "+err.Message {
		t.Fatal(got)
	}
}

func TestWaitRejectsAnEmptyPath(t *testing.T) {
	cmd := newWaitForCommand()
	for _, condition := range []string{"file", "file-changed"} {
		if err := cmd.ValidateArgs([]string{condition, ""}); err == nil {
			t.Errorf("%s accepted an empty path.", condition)
		}
		if err := cmd.ValidateArgs([]string{condition, "build ready"}); err != nil {
			t.Errorf("%s rejected a path with a space. Error %v.", condition, err)
		}
	}
}

func TestCommandIDAny(t *testing.T) {
	cmd := newWaitForCommand()
	if err := cmd.ParseFlags([]string{"-w", "build", "-s", "work", "--command-id", "pty-X:1"}); err != nil {
		t.Fatal(err)
	}
	choices, err := waitChoices(cmd, []string{"command-finished", "window-exit"})
	if err != nil || choices[0].params["command_id"] != "pty-X:1" || choices[1].params["command_id"] != nil {
		t.Fatalf("choices=%v err=%v", choices, err)
	}
	if _, err := waitChoices(cmd, []string{"window-idle", "window-exit"}); err == nil {
		t.Fatal("unused command ID")
	}
}
