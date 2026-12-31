package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type tmlOutputLimit int

func (w *tmlOutputLimit) Write(p []byte) (int, error) {
	if *w == 0 {
		return 0, io.ErrClosedPipe
	}
	*w--
	return len(p), nil
}

func TestTMLReturnsFailedWrites(t *testing.T) {
	raw := json.RawMessage(`{"surface":"s1","window_id":"w1","value":"ok","reason":"closed"}`)
	for _, o := range []tmlShowOptions{{}, {jsonOut: true}, {wait: true}, {wait: true, jsonOut: true}} {
		var out tmlOutputLimit
		if err := writeTMLShowResult(&out, raw, o); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("The command lost its result with %+v. Error %v.", o, err)
		}
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	for accepted := 0; accepted <= 1; accepted++ {
		line := `{"tml":{"name":"close","reason":"closed"}}` + "\n"
		client := daemonclient.New(a, bufio.NewReader(strings.NewReader(line)))
		out := tmlOutputLimit(accepted)
		if err := streamTMLEvents(client, raw, &out); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("The event stream lost line %d. Error %v.", accepted+1, err)
		}
	}
}
