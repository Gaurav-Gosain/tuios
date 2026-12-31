package main

import (
	"strings"
	"testing"
)

func TestLocalSessionRefusesAHost(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"work", "work"},
		{"local:work", "work"},
		{"local:build:work", "build:work"},
	} {
		got, err := localSession("set-agent-quiet", c.in)
		if err != nil || got != c.want {
			t.Errorf("ASSERTION: localSession(%q) = %q, %v, want %q", c.in, got, err, c.want)
		}
	}
	_, err := localSession("set-agent-quiet", "build:work")
	if err == nil || !strings.Contains(err.Error(), "build") {
		t.Fatalf("ASSERTION: localSession(build:work) = %v, want an error that names build", err)
	}
}

func TestInheritedSessionNameIsLiteral(t *testing.T) {
	for _, name := range []string{"", "work", "local:work", "build:work"} {
		t.Setenv("TUIOS_SESSION", name)
		host, sess, _, err := resolveTarget(paneSessionOr(""), "")
		if err != nil || host != "" || sess != name {
			t.Errorf("For %q the host is %q and the session is %q. Error %v.", name, host, sess, err)
		}
		if got, err := localSession("display-env", paneSessionOr("")); err != nil || got != name {
			t.Errorf("For %q the local session is %q. Error %v.", name, got, err)
		}
		if got := paneSessionOr("build:work"); got != "build:work" {
			t.Errorf("The session flag changed to %q.", got)
		}
	}
}
