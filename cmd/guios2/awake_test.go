//go:build linux || darwin

package main

import (
	"strings"
	"testing"
)

func TestKeepAwakeProblems(t *testing.T) {
	got := keepAwakeResult(keepAwakeReply{Error: "no assertion", SaveError: "read only"})
	for _, problem := range []string{"no assertion", "read only"} {
		if !strings.Contains(got, problem) {
			t.Errorf("missing %q in %q", problem, got)
		}
	}
}
