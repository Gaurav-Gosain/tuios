package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTMLPaneUsesTheResolvedSessionName(t *testing.T) {
	host, name, window, err := resolveTarget("local:build:work", "notes")
	if err != nil {
		t.Fatal(err)
	}
	o := paneViewOptions{host: host, session: name, window: window}
	win, ok := lookupTMLWindow(o, func(verb string, p any, _ time.Duration) (json.RawMessage, error) {
		params := p.(map[string]any)
		if params["session"] != "build:work" {
			t.Fatalf("The %s call changed the session name. Got %v.", verb, params)
		}
		switch verb {
		case "get-window":
			return json.RawMessage(`{"window_id":"w1"}`), nil
		case "list-windows":
			return json.RawMessage(`{"windows":[{"window_id":"w1","kind":"tml","surface":"s1"}]}`), nil
		case "session-info":
			return json.RawMessage(`{"session_name":"build:work"}`), nil
		default:
			t.Fatalf("Unexpected request %q.", verb)
			return nil, nil
		}
	})
	if !ok || win.session != "build:work" || win.surface != "s1" || win.id != "w1" {
		t.Fatalf("Unexpected window %+v.", win)
	}
}
