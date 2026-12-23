package pastequote

import (
	"os/exec"
	"testing"
)

var probeNames = []string{
	"plain.txt",
	"two words.txt",
	`notes\';touch PROBE;#.txt`,
	`it's \ here.txt`,
	`trail\`,
	`back\\slash'`,
	`a"b $HOME`,
	"semi;colon&amp|(x)",
	"%self",
	"=ls",
	`C:/";touch PROBE;#`,
	"C:/$(touch PROBE)",
	"C:\\a`touch PROBE`b",
	`c:/two words`,
	`C:\two words\it's`,
	"",
}

func readBack(t *testing.T, bin, shell, word string) (string, error) {
	t.Helper()
	args := []string{"-c", "printf '[%s]' " + word}
	if shell == "fish" {
		args = append([]string{"-N"}, args...)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestWordReadsBackInEachShell(t *testing.T) {
	ran := 0
	for _, shell := range []string{"fish", "bash", "zsh", "dash", "ksh", "mksh", "nu"} {
		bin, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		ran++
		for _, d := range []Dialect{DialectOf(shell), Unknown} {
			for _, name := range probeNames {
				if shell == "nu" && name == "" {
					continue
				}
				text, refusal := Word(d, name)
				if refusal != "" {
					if d == Unknown {
						continue
					}
					t.Errorf("%s: refused %q: %s", shell, name, refusal)
					continue
				}
				out, err := readBack(t, bin, shell, text)
				if err != nil || out != "["+name+"]" {
					t.Errorf("%s (dialect %d) reads %q as %q (%v), want [%s]", shell, d, text, out, err, name)
				}
			}
		}
	}
	if ran == 0 {
		t.Skip("no shell to run")
	}
}

func TestDoubledQuotesEveryPowerShellQuote(t *testing.T) {
	text, _ := Path(Doubled, "a'b‘c’d")
	if want := "'a''b‘‘c’’d'"; text != want {
		t.Errorf("Doubled gives %q, want %q", text, want)
	}
}

func TestDialectFor(t *testing.T) {
	cases := []struct {
		goos, program string
		want          Dialect
	}{
		{"linux", "/usr/bin/fish", Fish},
		{"linux", "-fish", Fish},
		{"darwin", "-zsh", POSIX},
		{"linux", "cmd", Unknown},
		{"linux", "xonsh", Unknown},
		{"windows", "", Doubled},
		{"windows", "cmd.exe", Cmd},
		{"windows", "PWSH.EXE", Doubled},
	}
	for _, c := range cases {
		if got := DialectFor(c.goos, c.program); got != c.want {
			t.Errorf("DialectFor(%q, %q) = %d, want %d", c.goos, c.program, got, c.want)
		}
	}
}
