//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestTellAgentWithoutAReadableConversation: tuios cannot read the
// conversation of this agent, so the text goes by the checks of ask-agent, and
// tell-agent says in one line what the daemon could prove.
func TestTellAgentWithoutAReadableConversation(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Setenv("TUIOS_SERVER", "")
	t.Setenv("TUIOS_PANE_ID", "")
	sock, err := session.GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var answer map[string]any
	asked := make(chan map[string]any, 4)
	serve := func(conn net.Conn) {
		defer conn.Close()
		in, out := json.NewDecoder(conn), json.NewEncoder(conn)
		for {
			var req struct {
				ID     json.RawMessage
				Verb   string
				Params map[string]any
			}
			if in.Decode(&req) != nil {
				return
			}
			reply := map[string]any{"error": map[string]any{"code": "unknown_verb", "message": req.Verb}}
			switch req.Verb {
			case "hello":
				reply = map[string]any{"result": map[string]any{"type": "hello", "protocol": 1, "min_protocol": 1, "daemon_version": version, "pid": 4242, "instance": "test"}}
			case "read-agent":
				reply = map[string]any{"error": map[string]any{"code": session.ErrVerbUnsupportedHarness, "message": "read-agent cannot read the conversation of opencode"}}
			case "ask-agent":
				asked <- req.Params
				reply = answer
			}
			reply["id"] = req.ID
			if out.Encode(reply) != nil {
				return
			}
		}
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(conn)
		}
	}()
	told := func(taken bool) map[string]any {
		return map[string]any{"result": map[string]any{"type": "agent_told", "id": "q-1", "name": "build", "prompt": map[string]any{"id": "q-1", "taken": taken}}}
	}
	for _, tc := range []struct {
		name   string
		answer map[string]any
		want   string
		code   int
	}{
		{"taken", told(true), "build took the text q-1.\n", 0},
		{"no proof", told(false), "tuios typed the text q-1 into build but could not confirm that the agent took it, so check the pane before you send it again.\n", answerExitLook},
		{"a draft", map[string]any{"error": map[string]any{"code": session.ErrVerbAgentBlocked, "message": "the input box contains a draft"}}, "", -1},
		{"an older daemon", map[string]any{"error": map[string]any{"code": session.ErrVerbInvalidParams, "message": "no parameter until", "hint": map[string]any{"param": "until"}}}, "", -1},
	} {
		answer = tc.answer
		var out bytes.Buffer
		err := runTellAgent(&out, "work", "build", "", "count the files", 100, false)
		if out.String() != tc.want {
			t.Errorf("%s: printed %q, want %q", tc.name, out.String(), tc.want)
		}
		status, exits := errors.AsType[*statusError](err)
		switch {
		case tc.code == 0 && err != nil, tc.code > 0 && (!exits || status.code != tc.code), tc.code < 0 && err == nil:
			t.Errorf("%s: ended with %v", tc.name, err)
		}
		if tc.name == "an older daemon" && (err == nil || !strings.Contains(err.Error(), "too old")) {
			t.Errorf("an older daemon: %v", err)
		}
		if p := <-asked; p["until"] != "taken" || p["text"] != "count the files" || p["allow_blocked"] != nil || p["force"] != nil {
			t.Errorf("%s: asked with %v", tc.name, p)
		}
	}
}
