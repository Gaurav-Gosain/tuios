package harness

import (
	"encoding/json"
	"slices"
	"testing"
)

// TestTrustFolderPassesOneFolder: the path is one quoted string, whatever it
// holds, so a folder's name cannot add a setting.
func TestTrustFolderPassesOneFolder(t *testing.T) {
	l := Launch{TrustArgs: []string{"--settings", `{"trustedWorkspaces":["{path}"]}`}, TrustFlagOnce: true}
	if err := l.checkTrustArgs(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/home/u/app", `/home/u/a"],"permissions":["x`, `/home/u/back\slash`, "/home/u/{path}"} {
		args, ok := l.TrustFolder(path, nil)
		if !ok {
			t.Fatalf("%q was refused", path)
		}
		var got map[string][]string
		if err := json.Unmarshal([]byte(args[1]), &got); err != nil || len(got) != 1 || !slices.Equal(got["trustedWorkspaces"], []string{path}) {
			t.Errorf("%q became %s (%v)", path, args[1], err)
		}
	}
	for _, path := range []string{"app", "/home/u/a\nb", "/home/u/\xff"} {
		if args, ok := l.TrustFolder(path, nil); ok {
			t.Errorf("%q was passed as %q", path, args)
		}
	}
	for _, own := range [][]string{{"--settings", "{}"}, {"--settings={}"}} {
		if args, ok := l.TrustFolder("/home/u/app", own); ok {
			t.Errorf("a launch with its own %q also got %q", own, args)
		}
	}
}

// TestTrustArgsAreChecked: a manifest that would pass the folder unquoted, or
// not at all, does not load.
func TestTrustArgsAreChecked(t *testing.T) {
	for _, args := range [][]string{
		{"trust", `"{path}"`},
		{"--trust"},
		{"--trust", "{path}"},
		{"--trust", `"{path}"`, `"{path}"`},
		{"--trust=1", `"{path}"`},
	} {
		if err := (&Launch{TrustArgs: args}).checkTrustArgs(); err == nil {
			t.Errorf("%q loaded", args)
		}
	}
	if err := (&Launch{TrustFlagOnce: true}).checkTrustArgs(); err == nil {
		t.Error("trust_flag_once loaded with no trust_args")
	}
}
