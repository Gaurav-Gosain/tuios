package cli

import (
	"bytes"
	"context"
	"runtime"
	"testing"
)

func TestTMLSourceNeedsCompleteOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Uses sh and printf.")
	}
	got, err := runCommand(t.Context(), shellLine("printf '12%1048574s' ''"), true)
	if err != nil || len(got) != spinKeep || string(bytes.TrimSpace(got)) != "12" {
		t.Fatalf("The command lost a value at the limit. Got %d bytes and %v.", len(got), err)
	}
	got, err = runCommand(t.Context(), shellLine("printf '12%1048575s' ''"), true)
	if err == nil || len(got) != 0 {
		t.Fatalf("The app accepted a partial reading. Got %d bytes and %v.", len(got), err)
	}
	got, err = runCommand(t.Context(), shellLine("printf '12'; printf 'note' >&2"), true)
	if err != nil || string(got) != "12" {
		t.Fatalf("The app mixed the data and the message. Got %q and %v.", got, err)
	}
	got, err = runCommand(t.Context(), shellLine("printf '12'; printf 'failed' >&2; exit 1"), true)
	if err == nil || string(got) != "failed" {
		t.Fatalf("The command lost the error message. Got %q and %v.", got, err)
	}
}

func TestFailedReadingKeepsItsTime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Uses sh and printf.")
	}
	r := start(t, `<tml version="1" id="tuios-app"><state>{"score":9,"score_time":"old","score_error":""}</state><text>{state.score}</text></tml>`)
	old := r.app.s.State()["score"]
	d := &dataSource{app: true, ptr: "/score", format: "json", cmd: "printf '12%1048575s' ''"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go r.app.loop(ctx, d, "")
	r.until(t, func() bool {
		state := r.app.s.State()
		return state["score_time"] != "old" || state["score_error"] != ""
	})
	state := r.app.s.State()
	if state["score"] != old || state["score_time"] != "old" || state["score_error"] == "" {
		t.Fatalf("The app did not keep its previous reading. Got %v.", state)
	}
}
