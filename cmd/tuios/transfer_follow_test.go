package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/progstatus"
)

func TestCopyHeadingUsesTerminalForeground(t *testing.T) {
	f := follower{pal: theme.UIPtr(), width: 80}
	r := &copyRow{State: "running", Name: "notes.tar", Dst: session.Endpoint{Host: "build", Path: "/notes.tar"}}
	want := lipgloss.NewStyle().Bold(true).Render("notes.tar") + "  to build:/notes.tar"
	if got := f.block(r)[0]; got != want {
		t.Fatalf("heading = %q, want %q", got, want)
	}
}

func listAnswers(t *testing.T, answers ...string) *session.VerbClient {
	t.Helper()
	near, far := net.Pipe()
	t.Cleanup(func() { _, _ = near.Close(), far.Close() })
	go func() {
		defer func() { _ = far.Close() }()
		in := bufio.NewReader(far)
		for _, answer := range answers {
			line, err := in.ReadBytes('\n')
			var req struct {
				ID json.RawMessage `json:"id"`
			}
			if err != nil || json.Unmarshal(line, &req) != nil {
				return
			}
			if answer == "" {
				return
			}
			_, _ = far.Write([]byte(`{"id":` + string(req.ID) + "," + answer + "}\n"))
		}
	}()
	return daemonclient.New(near, nil)
}

// TestTheFollowerOfACopyEndsWithoutEvents gives the follower a stream that says
// nothing. It must still find the end of the copy, or say that it lost it.
//
// Negative control: without quiet in run, the follower never ends. Without
// noteLost, it never ends for a copy that the daemon does not have.
func TestTheFollowerOfACopyEndsWithoutEvents(t *testing.T) {
	running := `"result":{"transfers":[{"id":"c1","name":"a.bin","state":"running"}]}`
	done := `"result":{"transfers":[{"id":"c1","name":"a.bin","state":"done"}]}`
	for _, c := range []struct {
		name          string
		first, second []string
		code          int
		says          string
	}{
		{"the end is not said", []string{running, done}, nil, 0, "Copied a.bin"},
		{"the grant is gone", []string{running, `"error":{"code":"forbidden","message":"no"}`}, nil, 4, "The copy goes on in the daemon"},
		{"the copy is not in the list", []string{running, `"error":{"code":"no_transfer","message":"no"}`}, nil, 1, "does not have this copy"},
		{"the connection closes before the answer", []string{running, ""}, []string{done}, 0, "Copied a.bin"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var said bytes.Buffer
			f := newFollower(listAnswers(t, c.first...), outPlain, true)
			f.stdout, f.stderr = &said, &said
			f.dial = func() (*session.VerbClient, error) { return listAnswers(t, c.second...), nil }
			f.add(&copyRow{ID: "c1", Name: "a.bin", State: "running"})
			stop := make(chan struct{})
			late := time.AfterFunc(15*time.Second, func() { close(stop) })
			f.run(stop)
			if !late.Stop() {
				t.Fatal("the follower did not end")
			}
			if code := f.summary(); code != c.code || !strings.Contains(said.String(), c.says) {
				t.Errorf("exit %d, want %d. It said:\n%s", code, c.code, said.String())
			}
		})
	}
}

func TestTransferStatusDoesNotClaimSkippedFilesWereCopied(t *testing.T) {
	for _, tc := range []struct {
		name     string
		row      copyRow
		explicit bool
		want     progstatus.State
	}{
		{"unresolved conflict", copyRow{ConflictsLeft: 1}, false, progstatus.Error},
		{"default skip", copyRow{ConflictsSkipped: 1}, false, progstatus.Error},
		{"requested skip", copyRow{ConflictsSkipped: 1}, true, progstatus.Done},
		{"identical", copyRow{Same: 1, FilesDone: 1}, false, progstatus.Done},
		{"copied", copyRow{FilesDone: 1}, false, progstatus.Done},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			tc.row.State, tc.row.Name, tc.row.Target = "done", "notes", "/tmp/notes"
			f := follower{ids: []string{"1"}, rows: map[string]*copyRow{"1": &tc.row},
				explicit: tc.explicit, status: &transferStatus{w: &buf}}
			f.reportStatus(true)
			body := strings.TrimSuffix(strings.TrimPrefix(buf.String(), "\x1b]7501;"), "\x1b\\")
			r, ok := progstatus.Parse([]byte(body), buf.Len())
			if !ok || r.State != tc.want || strings.HasPrefix(r.Msg, "Copied ") != (tc.name == "copied") {
				t.Errorf("status = %q, %q", r.State, r.Msg)
			}
		})
	}
}
