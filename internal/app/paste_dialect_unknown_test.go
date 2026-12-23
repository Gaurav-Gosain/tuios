package app

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

// TestAPathForAnUnknownProgramReadsBackInEveryShell: a pane on another
// machine at a shell prompt reports no foreground program, and the program
// is unknown. fish reads \' and \\ inside single quotes as escapes, and
// nushell has no escape for a quote inside single quotes, so the POSIX form
// of a name with a quote or a backslash ran part of the name as commands in
// one of them. A pasted path for an unknown program must read back as the
// name in fish, POSIX sh and nushell, or not be pasted. A name with a quote and a
// backslash has no form that PowerShell and fish read the same way.
func TestAPathForAnUnknownProgramReadsBackInEveryShell(t *testing.T) {
	type shell struct {
		bin  string
		args func(text string) []string
	}
	var shells []shell
	for _, s := range []struct {
		name string
		args func(text string) []string
	}{
		{"sh", func(text string) []string { return []string{"-c", "printf '%s' " + text} }},
		{"fish", func(text string) []string { return []string{"--no-config", "-c", "printf '%s' " + text} }},
		{"nu", func(text string) []string { return []string{"-n", "-c", "print -n " + text} }},
	} {
		bin, err := exec.LookPath(s.name)
		if err != nil {
			t.Logf("%s is not installed", s.name)
			continue
		}
		shells = append(shells, shell{bin, s.args})
	}
	if len(shells) < 2 {
		t.Skip("fewer than two of sh, fish and nu are installed")
	}
	pasted := map[string]bool{
		"/tmp/plain.txt":                 true,
		"/tmp/two words.txt":             true,
		"/tmp/it's here.txt":             true,
		"/tmp/a\\b; echo ran":            true,
		"/tmp/qq\\'; echo ran; echo \\'": false,
		"/tmp/x'; echo ran; '":           true,
		"/tmp/x' $(echo ran) '":          false,
		"/tmp/dir\\":                     false,
		"/tmp/x\\\\'; echo ran #":        false,
		"/tmp/q\"; echo ran; \"":         true,
		"/tmp/x' `echo ran` '":           false,
		"/tmp/x'!!'":                     false,
	}
	for name, want := range pasted {
		text, refusal := pastequote.Path(pastequote.DialectOf(""), name)
		if refusal != "" {
			if want {
				t.Errorf("a plain name %q was refused: %s", name, refusal)
			}
			continue
		}
		for _, sh := range shells {
			out, err := exec.Command(sh.bin, sh.args(text)...).CombinedOutput()
			if err != nil || string(out) != name {
				t.Errorf("ASSERTION: %s read the pasted %s back as %q (%v), want %q", sh.bin, text, strings.TrimSpace(string(out)), err, name)
			}
		}
	}
}
