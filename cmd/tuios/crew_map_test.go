package main

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCrewOlderMachine(t *testing.T) {
	c, server := net.Pipe()
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	target := verbTarget{host: "west", client: daemonclient.New(c, bufio.NewReader(c))}
	go func() {
		defer server.Close()
		in := bufio.NewReader(server)
		first, _ := in.ReadString('\n')
		if !strings.Contains(first, `"crew-map"`) {
			return
		}
		fmt.Fprintln(server, `{"error":{"code":"unknown_verb","message":"old host"}}`)
		next, _ := in.ReadString('\n')
		if !strings.Contains(next, `"list-agents"`) || !strings.Contains(next, `"session":"team"`) || strings.Contains(next, `"watch"`) {
			return
		}
		fmt.Fprintln(server, `{"result":{"type":"agent_list","host":"spoof","agents":[{"session":"team","window_id":"a","meta":{"model":"model-x"},"agent_state_at":1798258391359690549}]}}`)
	}()
	var views []session.CrewMap
	err := target.crew("team", false, true, func(v session.CrewMap) error { views = append(views, v); return nil })
	if err != nil || len(views) != 1 {
		t.Fatalf("fallback: %v %+v", err, views)
	}
	v := views[0]
	if v.Type != "crew_map" || !v.Untrusted || v.Host != "west" || len(v.Events) != 0 || len(v.Agents) != 1 || v.Agents[0].Model != "model-x" || v.Agents[0].Since != 1798258391359690549 {
		t.Fatalf("%+v", v)
	}
}

func TestCrewOutput(t *testing.T) {
	v := session.CrewMap{Type: "crew_map", Host: "east", Agents: []session.CrewAgent{{Session: "team", Window: "abcdef012", Name: "one\nline", Harness: "codex", Model: "model-x", State: "working", Work: "finish\twork"}},
		Events:  []session.CrewEvent{{Session: "team", Kind: "mail", FromHost: "west", From: "lead", To: "abcdef012", Title: "hello\x1b[2J\nteam", At: 1798258391359690549}},
		Samples: []session.CrewSample{{Window: "abcdef012", Memory: 2 << 20}}}
	var out bytes.Buffer
	if err := printCrew(&out, v, false); err != nil {
		t.Fatal(err)
	}
	line := out.String()
	if strings.Count(line, "\n") != 3 || strings.ContainsAny(line, "\x1b\t") || !strings.Contains(line, "one line  codex model-x  working  finish work") || !strings.Contains(line, "west/lead -> abcdef01") || !strings.Contains(line, "CPU ?  2.0 MiB") {
		t.Fatal(line)
	}
	out.Reset()
	if err := printCrew(&out, v, true); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), `"at":1798258391359690549`) {
		t.Fatal(out.String())
	}
}

func TestCrewWatchEndOutput(t *testing.T) {
	c, server := net.Pipe()
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	target := verbTarget{host: "west", client: daemonclient.New(c, bufio.NewReader(c))}
	go func() {
		defer server.Close()
		_, _ = bufio.NewReader(server).ReadString('\n')
		fmt.Fprintln(server, `{"result":{"type":"crew_map","agents":[],"events":[]}}`)
		fmt.Fprintln(server, `{"type":"subscription-ended","host":"spoof","reason":"session_closed","body":"The session ended.","boot_id":"test"}`)
	}()
	var text, data bytes.Buffer
	err := target.crew("team", false, true, func(v session.CrewMap) error {
		if err := printCrew(&text, v, false); err != nil {
			return err
		}
		return printCrew(&data, v, true)
	})
	if err != nil {
		t.Fatal(err)
	}
	if text.String() != "west No agents.\nwest The session ended.\n" {
		t.Fatal(text.String())
	}
	lines := strings.Split(strings.TrimSpace(data.String()), "\n")
	if len(lines) != 2 || strings.Contains(lines[1], `"agents"`) || !strings.Contains(lines[1], `"type":"subscription-ended"`) ||
		!strings.Contains(lines[1], `"host":"west"`) || !strings.Contains(lines[1], `"reason":"session_closed"`) ||
		!strings.Contains(lines[1], `"boot_id":"test"`) {
		t.Fatal(data.String())
	}
}

func TestCrewOlderLocalDaemon(t *testing.T) {
	c, server := net.Pipe()
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	target := verbTarget{client: daemonclient.New(c, bufio.NewReader(c))}
	go func() {
		defer server.Close()
		_, _ = bufio.NewReader(server).ReadString('\n')
		fmt.Fprintln(server, `{"error":{"code":"unknown_verb","message":"unknown verb crew-map"}}`)
	}()
	var views []session.CrewMap
	err := target.crew("", true, true, func(v session.CrewMap) error {
		views = append(views, v)
		return nil
	})
	if err != nil || len(views) != 1 || views[0].Host != "local" {
		t.Fatalf("local host: %v %+v", err, views)
	}
	const message = "This machine runs an older tuios. Run 'tuios daemon upgrade' to see its agents."
	var out bytes.Buffer
	if err := printCrew(&out, views[0], false); err != nil || out.String() != "local "+message+"\n" {
		t.Fatalf("text: %v %q", err, out.String())
	}
	out.Reset()
	if err := printCrew(&out, views[0], true); err != nil || !strings.Contains(out.String(), `"host":"local"`) || !strings.Contains(out.String(), message) {
		t.Fatalf("JSON: %v %q", err, out.String())
	}
}
