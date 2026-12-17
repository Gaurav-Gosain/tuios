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
