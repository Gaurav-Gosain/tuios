package applist

import (
	"runtime"
	"testing"
)

// TestCommandLineQuotesExecArguments: the line the launcher types out is read
// by a shell, so every Exec argument has to reach it quoted.
func TestCommandLineQuotesExecArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows quotes by a different rule; this asserts the POSIX one")
	}
	e := Entry{Name: "term", Exec: []string{"/opt/bin/run it", "a b"}}
	if got, want := e.CommandLine(), `'/opt/bin/run it' 'a b'`; got != want {
		t.Fatalf("CommandLine = %q, want %q", got, want)
	}
}

// TestCommandLineHoldsForAnyShell: the launcher does not know which shell reads
// the line. PowerShell ends a string at a typographic quote, and no quotes keep
// a line break in every shell.
func TestCommandLineHoldsForAnyShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows quotes by a different rule; this asserts the POSIX one")
	}
	for word, want := range map[string]string{
		"it’s; id":     `/opt/bin/run "it’s; id"`,
		"it’s; \"id\"": "",
		"a\nb":         "",
		"a\x1b[31m":    "",
	} {
		e := Entry{Name: "term", Exec: []string{"/opt/bin/run", word}}
		if got := e.CommandLine(); got != want {
			t.Errorf("ASSERTION: CommandLine of %q = %q, want %q", word, got, want)
		}
	}
}
