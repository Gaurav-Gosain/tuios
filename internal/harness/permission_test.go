package harness

import (
	"slices"
	"testing"
)

// TestCodexStepsDownOnlyToModesCodexStartsIn holds the arguments that narrow
// a Codex child to the ones codex-cli 0.179.0 accepts. That release exits at
// once on --ask-for-approval untrusted, so a child of an agent that asks first
// steps down to the read-only sandbox. A command line that names untrusted is
// still ranked, for an older Codex.
func TestCodexStepsDownOnlyToModesCodexStartsIn(t *testing.T) {
	want := []string{"--sandbox", "read-only"}
	for _, limit := range []PermissionLevel{PermissionReadOnly, PermissionAsk} {
		args, level, ok := PermissionArgs("codex", limit)
		if !ok || level != PermissionReadOnly || !slices.Equal(args, want) {
			t.Errorf("a codex child held to %q starts with %q at %q (ok %v), want %q", limit, args, level, ok, want)
		}
	}
	p, ok := PermissionOf("codex", []string{"codex", "-a", "untrusted"}, nil)
	if !ok || !p.Known || p.Level != PermissionAsk {
		t.Errorf("codex -a untrusted reads as %+v (ok %v), want a known mode that asks first", p, ok)
	}
}
