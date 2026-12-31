package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestTMLCloseEmitKeepsTheStreamOpen(t *testing.T) {
	const opened = `{"surface":"s1"}`
	const events = `{"tml":{"surface":"s1","name":"close"}}
{"tml":{"surface":"s1","name":"next"}}
{"tml":{"surface":"s1","name":"close","reason":"closed"}}
`
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	client := daemonclient.New(a, bufio.NewReader(strings.NewReader(events)))
	var out bytes.Buffer
	if err := streamTMLEvents(client, json.RawMessage(opened), &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != opened+"\n"+events {
		t.Fatalf("The stream stopped before the surface closed. Got %q.", got)
	}
}
