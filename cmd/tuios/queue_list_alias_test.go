package main

import (
	"slices"
	"testing"
)

func TestQueueListAliasPreservesText(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		name string
		text []string
	}{
		{[]string{"list"}, "ls", nil},
		{[]string{"ls"}, "ls", nil},
		{[]string{"-w", "pane", "list", "--json"}, "ls", nil},
		{[]string{"continue"}, "queue", []string{"continue"}},
		{[]string{"two", "words"}, "queue", []string{"two", "words"}},
		{[]string{"--", "list"}, "queue", []string{"list"}},
		{[]string{"--", "--help"}, "queue", []string{"--help"}},
		{[]string{"--", "-x"}, "queue", []string{"-x"}},
	} {
		root := newQueueCommand()
		cmd, rest, err := root.Find(tc.argv)
		if err != nil {
			t.Fatal(err)
		}
		cmd.InitDefaultHelpFlag()
		if err := cmd.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		args := cmd.Flags().Args()
		if err := cmd.ValidateArgs(args); err != nil {
			t.Errorf("%q: %v", tc.argv, err)
			continue
		}
		if cmd.Name() != tc.name || !slices.Equal(args, tc.text) {
			t.Errorf("%q selected %q with %q, want %q with %q", tc.argv, cmd.Name(), args, tc.name, tc.text)
		}
	}
}
