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

// TestCodexOptionsAreReadHoweverTheyAreWritten has one mode in the forms that
// Codex takes, and command lines that name two modes for one option.
func TestCodexOptionsAreReadHoweverTheyAreWritten(t *testing.T) {
	for _, tc := range []struct {
		argv         []string
		level, floor PermissionLevel
		known        bool
	}{
		{[]string{"-c", `sandbox_mode="workspace-write"`, "-c", `approval_policy="never"`}, PermissionAuto, PermissionAuto, true},
		{[]string{"-c", `sandbox_mode = "workspace-write"`, "-c", `approval_policy = 'never'`}, PermissionAuto, PermissionAuto, true},
		{[]string{"-c", "sandbox_mode\t=danger-full-access", "-c", "\napproval_policy\n=\t'never'"}, PermissionFull, PermissionFull, true},
		{[]string{"-csandbox_mode=workspace-write", "--config=approval_policy=never"}, PermissionAuto, PermissionAuto, true},
		{[]string{"-sworkspace-write", "-a=never"}, PermissionAuto, PermissionAuto, true},
		{[]string{"-sdanger-full-access", "-anever"}, PermissionFull, PermissionFull, true},
		{[]string{"-s", "danger-full-access", "-s", "read-only", "-a", "never"}, PermissionFull, PermissionReadOnly, true},
		{[]string{"-c", "model=x", "-s", "read-only"}, PermissionReadOnly, PermissionReadOnly, true},
		{[]string{"-c", "sandbox_mode=new-mode"}, PermissionEdits, PermissionEdits, false},
	} {
		p, _ := PermissionOf("codex", append([]string{"codex"}, tc.argv...), nil)
		if p.Known != tc.known || p.Level != tc.level || p.Floor != tc.floor {
			t.Errorf("codex %q reads as %s to %s (known %v), want %s to %s (known %v)",
				tc.argv, p.Floor, p.Level, p.Known, tc.floor, tc.level, tc.known)
		}
	}
}
