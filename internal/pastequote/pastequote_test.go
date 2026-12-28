package pastequote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

var probeNames = []string{
	"plain.txt",
	"two words.txt",
	`notes\';touch PROBE;#.txt`,
	`it's \ here.txt`,
	"it's here.txt",
	"what's up!.png",
	"it's $10.pdf",
	`trail\`,
	`back\\slash'`,
	`a"b $HOME`,
	`a'b";touch PROBE;#`,
	"semi;colon&amp|(x)",
	"%self",
	"%a%b",
	"=ls",
	"~/x",
	"a!b",
	"!!",
	"a!b!c' d",
	`C:/";touch PROBE;#`,
	"C:/$(touch PROBE)",
	"it's $(touch PROBE)",
	"C:\\a`touch PROBE`b",
	`c:/two words`,
	`C:\two words\it's`,
	"foo’;touch PROBE;#",
	"foo‘;touch PROBE;#",
	"foo”;touch PROBE;#",
	"it's “x”;touch PROBE;#",
	"-rf",
}

var probeShells = []struct {
	name  string
	print string
	args  []string
}{
	{"bash", "printf", []string{"--norc"}},
	{"zsh", "printf", []string{"-f"}},
	{"dash", "printf", nil},
	{"ksh", "printf", nil},
	{"mksh", "printf", nil},
	{"fish", "printf", []string{"--no-config"}},
	{"nu", "^printf", []string{"-n"}},
	{"tcsh", "printf", []string{"-f"}},
	{"csh", "printf", []string{"-f"}},
	{"pwsh", "/usr/bin/printf", []string{"-NoProfile", "-NonInteractive", "-File"}},
	{"elvish", "e:printf", []string{"-norc"}},
}

// TestTextReadsBackInEachShell gives the quoted names to each shell that is
// installed. The shell must print the names, and no name may run a command.
func TestTextReadsBackInEachShell(t *testing.T) {
	ran := 0
	for _, shell := range probeShells {
		bin, err := exec.LookPath(shell.name)
		if err != nil {
			continue
		}
		ran++
		own := DialectOf(shell.name)
		dialects := []Dialect{own, Unknown}
		if own == POSIX || own == Fish {
			dialects = append(dialects, Agent)
		}
		for _, d := range dialects {
			var script, want strings.Builder
			for _, name := range probeNames {
				text, why := Word(d, name)
				if why != "" {
					if d != Unknown {
						t.Errorf("%s: refused %q: %s", shell.name, name, why)
					}
					continue
				}
				script.WriteString(shell.print + " '[%s]\\n' " + text + "\n")
				want.WriteString("[" + name + "]\n")
			}
			dir := t.TempDir()
			file := filepath.Join(dir, "probe.ps1")
			if err := os.WriteFile(file, []byte(script.String()), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, append(append([]string{}, shell.args...), file)...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil || string(out) != want.String() {
				t.Errorf("ASSERTION: %s (dialect %d) printed (%v)\n%s\nwant\n%s\nscript\n%s", shell.name, d, err, out, want.String(), script.String())
			}
			if _, err := os.Stat(filepath.Join(dir, "PROBE")); err == nil {
				t.Errorf("ASSERTION: %s (dialect %d) ran a part of a name", shell.name, d)
			}
		}
	}
	if ran == 0 {
		t.Skip("no shell to run")
	}
}

// TestAnUnknownShellRefusesOnlyWhatNoQuotesHold lists what a pane with an
// unknown shell takes. PowerShell reads the typographic quotes as quotes, and
// csh reads a ! in each kind of quotes.
func TestAnUnknownShellRefusesOnlyWhatNoQuotesHold(t *testing.T) {
	for name, want := range map[string]string{
		"plain.txt":          "plain.txt",
		"two words.txt":      "'two words.txt'",
		"it's here.txt":      `"it's here.txt"`,
		"foo’;touch PROBE;#": `"foo’;touch PROBE;#"`,
		"foo”;touch PROBE;#": "'foo”;touch PROBE;#'",
		`a"b $HOME`:          `'a"b $HOME'`,
		`a\b c`:              `'a\b c'`,
		`a'b";touch PROBE;#`: "",
		"a!b":                "",
		"it's $10.pdf":       "",
		"it's “x”":           "",
		`it's a\b`:           "",
		`trail\`:             "",
		"’$x":                "",
	} {
		text, refusal := Path(Unknown, name)
		if text != want {
			t.Errorf("Path(Unknown, %q) = %q (%s), want %q", name, text, refusal, want)
		}
		if want == "" && !strings.Contains(refusal, "tuios does not know the shell") {
			t.Errorf("Path(Unknown, %q) refuses with %q, want the reason", name, refusal)
		}
	}
}

// TestAnAgentTakesEveryName: an agent reads a path as text, so a name with
// quotes, a $ or a ! must reach it.
func TestAnAgentTakesEveryName(t *testing.T) {
	for name, want := range map[string]string{
		"/home/user/what's up!.png":                 `"/home/user/what's up!.png"`,
		"/home/user/it's $10.pdf":                   `'/home/user/it'\''s $10.pdf'`,
		"/home/user/a!b.png":                        "'/home/user/a!b.png'",
		`C:\Users\O'Brien\report.png`:               `"C:\Users\O'Brien\report.png"`,
		`\\srv\a b\x.png`:                           `'\\srv\a b\x.png'`,
		`C:\a\x.png`:                                `C:\a\x.png`,
		"-x.png":                                    "./-x.png",
		"/tmp/a" + string(rune(0x202e)) + "gnp.exe": "'/tmp/a\\" + "u202e" + "gnp.exe'",
	} {
		for _, program := range []string{"claude", "claude.exe", "codex", "/usr/bin/gemini"} {
			if text, refusal := Path(DialectOf(program), name); text != want {
				t.Errorf("%s: %q gives %q (%s), want %q", program, name, text, refusal, want)
			}
		}
	}
	if text, refusal := Path(Agent, "a\nb"); refusal == "" {
		t.Errorf("a line break reached an agent as %q", text)
	}
}

// TestHiddenDirectionMarksReachNoShell: the marks make a name look like
// another one on the screen.
func TestHiddenDirectionMarksReachNoShell(t *testing.T) {
	for _, r := range []rune{0x061c, 0x200e, 0x200f, 0x202a, 0x202d, 0x202e, 0x2066, 0x2069} {
		name := "a" + string(r) + "b"
		for d := POSIX; d <= Agent; d++ {
			text, why := Word(d, name)
			if strings.ContainsRune(text, r) {
				t.Errorf("dialect %d gives %q", d, text)
			}
			if d != Agent && !strings.Contains(why, "direction") {
				t.Errorf("dialect %d refuses %q with %q, want the reason", d, name, why)
			}
		}
	}
}

// TestAPathIsNotAnOption: a file can be named -rf.
func TestAPathIsNotAnOption(t *testing.T) {
	for d := POSIX; d <= Agent; d++ {
		if text, _ := Path(d, "-rf"); text != "./-rf" {
			t.Errorf("dialect %d gives the path -rf as %q", d, text)
		}
		if text, _ := Word(d, "-rf"); text != "-rf" {
			t.Errorf("dialect %d gives the word -rf as %q", d, text)
		}
	}
}

// TestPowerShellRefusesItsStopParsingMark: no quotes change what --% means to
// PowerShell, and it takes the words after it as they are.
func TestPowerShellRefusesItsStopParsingMark(t *testing.T) {
	for _, d := range []Dialect{PowerShell, Windows, Unknown} {
		if text, why := Word(d, "--%"); why == "" {
			t.Errorf("dialect %d gives --%% as %s", d, text)
		}
	}
	if text, _ := Word(POSIX, "--%"); text != "--%" {
		t.Errorf("POSIX gives --%% as %s", text)
	}
}

func TestCmdQuotes(t *testing.T) {
	for name, want := range map[string]string{
		`C:\Docs\ann\Q4_$50k.pdf`: `"C:\Docs\ann\Q4_$50k.pdf"`,
		`C:\Docs\ann\~$doc.docx`:  `"C:\Docs\ann\~$doc.docx"`,
		"C:\\a`b":                 "\"C:\\a`b\"",
		`C:\my dir\`:              `"C:\my dir\\"`,
		`C:\a&calc`:               `"C:\a&calc"`,
		`C:\100%.txt`:             `"C:\100%.txt"`,
		`C:\what!.txt`:            `"C:\what!.txt"`,
		`C:\a.txt`:                `C:\a.txt`,
	} {
		if text, refusal := Path(Cmd, name); text != want {
			t.Errorf("Path(Cmd, %q) = %q (%s), want %q", name, text, refusal, want)
		}
	}
	for _, name := range []string{"%PATH%", "!PATH!", `a"&calc`} {
		text, refusal := Path(Cmd, name)
		if text != "" || !strings.Contains(refusal, "and cmd ") {
			t.Errorf("Path(Cmd, %q) = %q with %q, want a refusal that names cmd", name, text, refusal)
		}
	}
}

// TestAnUnknownWindowsShell: the shell can be cmd, PowerShell or nushell. cmd
// reads no single quotes, PowerShell expands a $ in double quotes, and nushell
// reads \n and \t there. So a path in quotes has forward slashes, which name the
// same file, and what no quotes hold in all three is refused.
func TestAnUnknownWindowsShell(t *testing.T) {
	for name, want := range map[string]string{
		`C:\a.txt`:                    `C:\a.txt`,
		`C:\new\tab.txt`:              `C:\new\tab.txt`,
		`C:\a b&calc`:                 `"C:/a b&calc"`,
		`C:\new\tab 1`:                `"C:/new/tab 1"`,
		`C:\my docs\`:                 `"C:/my docs/"`,
		`C:\Users\O'Brien\report.png`: `"C:/Users/O'Brien/report.png"`,
		`\\srv\a b`:                   `"//srv/a b"`,
		`my docs\new.txt`:             `"my docs/new.txt"`,
		`\\?\C:\a b`:                  "",
		`\\.\pipe\a b`:                "",
		`C:\~$doc.docx`:               "",
		`C:\my docs\$10.pdf`:          "",
		`C:\pasted\a$b;echo PWNED`:    "",
		`C:\a)b$c`:                    "",
		`C:\pasted\a!PATH!.txt`:       "",
		"!PATH!":                      "",
		`C:\$(calc)&calc`:             "",
		`C:\it's $x`:                  "",
		`C:\%PATH%`:                   "",
		"C:\\a`b":                     "",
	} {
		if text, refusal := Path(Windows, name); text != want || (refusal == "") != (want != "") {
			t.Errorf("Path(Windows, %q) = %q (%s), want %q", name, text, refusal, want)
		}
	}
	for word, want := range map[string]string{
		`C:\Program Files\a.exe`: `"C:/Program Files/a.exe"`,
		"two words":              `"two words"`,
		`line\none two`:          "",
		`it's\`:                  "",
	} {
		if text, why := Word(Windows, word); text != want || (why == "") != (want != "") {
			t.Errorf("Word(Windows, %q) = %q (%s), want %q", word, text, why, want)
		}
	}
}

func TestTargetDialect(t *testing.T) {
	for _, c := range []struct {
		target Target
		want   Dialect
	}{
		{Target{GOOS: "linux", Program: "/usr/bin/fish"}, Fish},
		{Target{GOOS: "linux", Program: "-fish"}, Fish},
		{Target{GOOS: "darwin", Program: "-zsh"}, POSIX},
		{Target{GOOS: "linux", Program: "cmd"}, Unknown},
		{Target{Program: "cmd"}, Unknown},
		{Target{Program: "cmd.exe"}, Cmd},
		{Target{Program: "cmd", Dir: `C:\Docs`}, Cmd},
		{Target{Program: "", Dir: `C:\Docs`}, Windows},
		{Target{Program: "", Dir: "/home/ann"}, Unknown},
		{Target{Program: "claude.exe"}, Agent},
		{Target{GOOS: "linux", Program: "xonsh"}, Unknown},
		{Target{GOOS: "windows"}, Windows},
		{Target{GOOS: "windows", Program: "PWSH.EXE"}, PowerShell},
		{Target{GOOS: "linux", Program: "node", Agent: true}, Agent},
		{Target{GOOS: "linux", Program: "node"}, Unknown},
		{Target{GOOS: "linux", Program: "xonsh", Agent: true}, Unknown},
		{Target{GOOS: "linux", Program: "", Agent: true}, Unknown},
		{Target{GOOS: "linux", Program: "fish", Agent: true}, Fish},
	} {
		if got := c.target.Dialect(); got != c.want {
			t.Errorf("%+v gives dialect %d, want %d", c.target, got, c.want)
		}
	}
}

// TestEveryKnownAgentIsAnAgent: a new agent manifest needs its program here
// too, or a path dropped on it can be refused.
func TestEveryKnownAgentIsAnAgent(t *testing.T) {
	reg, _ := harness.Load()
	for _, id := range reg.IDs() {
		m := reg.Lookup(id)
		for _, name := range append(append([]string{}, m.Detect.Comm...), m.Detect.Argv0...) {
			if DialectOf(name) != Agent {
				t.Errorf("the program %s of %s is not in agentPrograms", name, id)
			}
		}
	}
}
