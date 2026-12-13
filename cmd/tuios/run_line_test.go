package main

import (
	"os/exec"
	"testing"
)

// TestRunLineKeepsEachWordOneArgument types the line run builds into a shell
// and checks that a word holding "; exit 7" reaches sh -c and never ends the
// shell it is typed into.
func TestRunLineKeepsEachWordOneArgument(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"sh", "-c", "echo hi; exit 7"}, "hi\nalive 7\n"},
		{[]string{"echo hi && echo there"}, "hi\nthere\nalive 0\n"},
		{[]string{"printf", "%s|", "it's", "", "a b"}, "it's||a b|alive 0\n"},
		{[]string{"FOO=bar", "sh", "-c", "echo $FOO"}, "bar\nalive 0\n"},
	}
	for _, c := range cases {
		line := runLine(c.args)
		out, err := exec.Command("sh", "-c", line+"\necho alive $?").Output()
		if err != nil {
			t.Fatalf("line %q ended the shell: %v (output %q)", line, err, out)
		}
		if string(out) != c.want {
			t.Errorf("args %q gave line %q, output %q, want %q", c.args, line, out, c.want)
		}
	}
}
