package main

import "testing"

func TestPipeOptionsBeforeDial(t *testing.T) {
	for _, tc := range []struct {
		args []string
		ok   bool
	}{
		{nil, true},
		{[]string{"-f", ""}, false},
		{[]string{""}, false},
		{[]string{"--max-size", "4MiB", "cat"}, false},
		{[]string{"--keep", "2", "cat"}, false},
		{[]string{"--list", "--keep", "2"}, false},
		{[]string{"--log", "--keep", "0"}, false},
		{[]string{"--log", "--max-size", ""}, false},
		{[]string{"--log", "--keep", "1"}, true},
		{[]string{"-f", "build.log", "--max-size", "8MiB"}, true},
		{[]string{"cat"}, true},
	} {
		cmd := newPipePaneCommand()
		if err := cmd.ParseFlags(tc.args); err != nil {
			t.Fatal(err)
		}
		if err := cmd.ValidateArgs(cmd.Flags().Args()); (err == nil) != tc.ok {
			t.Errorf("Arguments %q gave %v. Expected valid = %v.", tc.args, err, tc.ok)
		}
	}
}
