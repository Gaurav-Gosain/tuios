// Package pastequote quotes a file path or a word so that the shell or
// program in a pane reads it back as one word. Every path that tuios or guios
// writes into a pane goes through it.
package pastequote

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Dialect is the quoting rule of a program that reads typed text.
type Dialect int

const (
	POSIX Dialect = iota
	// Unknown is a program that can be any shell of a Unix machine. Its text
	// means the same in POSIX shells, fish, nushell, PowerShell, elvish and
	// csh.
	Unknown
	Fish
	Nu
	// PowerShell also reads the typographic single quotes as quotes.
	PowerShell
	Elvish
	Cmd
	Csh
	// Windows is a program that can be any shell of a Windows machine. Its text
	// means the same in cmd, PowerShell and nushell. A path in quotes gets
	// forward slashes, because nushell reads a backslash there as an escape.
	Windows
	// Agent is a coding agent. It reads the path as text of a prompt, and no
	// shell reads it. The quotes show the agent where the path ends, and a mark
	// that changes the direction of text shows as its number.
	Agent
)

var agentPrograms = []string{
	"aider", "agy", "amp", "amp-local", "claude", "claude-code", "cline", ".cline",
	"codex", "copilot", "crush", "cursor-agent", "devin", "droid", "gemini",
	"github-copilot", "goose", "grok", "grok-build", "hermes", "hermes-agent",
	"kilo", "kilocode", "kimi", "kimi-cli", "kiro-cli", "letta", "maki", "omh",
	"omp", "opencode", "pi", "qoder", "qodercli", "qodercn", "qoderclicn", "qwen",
	"vibe", "vibe-rs",
}

func programName(program string) string {
	program = strings.ToLower(program[strings.LastIndexAny(program, `/\`)+1:])
	return strings.TrimSuffix(strings.TrimPrefix(program, "-"), ".exe")
}

// DialectOf returns the dialect of a program name or path, as "fish" or
// "/usr/bin/bash".
func DialectOf(program string) Dialect {
	name := programName(program)
	switch name {
	case "fish":
		return Fish
	case "nu", "nushell":
		return Nu
	case "pwsh", "powershell":
		return PowerShell
	case "elvish":
		return Elvish
	case "cmd":
		return Cmd
	case "csh", "tcsh":
		return Csh
	case "sh", "bash", "rbash", "zsh", "dash", "ksh", "ksh93", "mksh", "lksh",
		"oksh", "loksh", "pdksh", "posh", "yash", "ash", "hush":
		return POSIX
	}
	if slices.Contains(agentPrograms, name) {
		return Agent
	}
	return Unknown
}

// Target is what is known about the pane that gets the text.
type Target struct {
	// GOOS is the system the pane runs on, or "" when it is not known.
	GOOS string
	// Program is the program that reads the text, or "" when it is not known.
	Program string
	// Dir is the folder of the pane. It tells a Windows machine when GOOS is
	// empty.
	Dir string
	// Agent says that a coding agent runs in the pane. It counts only while
	// Program is an interpreter that agents run under, because the mark can be
	// older than the program.
	Agent bool
}

// Dialect returns the dialect of the program in the pane.
func (t Target) Dialect() Dialect {
	windows := t.GOOS == "windows"
	if t.GOOS == "" {
		windows = windowsPath(t.Dir) || strings.HasSuffix(strings.ToLower(t.Program), ".exe")
	}
	d := DialectOf(t.Program)
	switch {
	case d == Cmd && !windows:
		return Unknown
	case d != Unknown:
		return d
	case t.Agent && agentRuntime(t.Program):
		return Agent
	case windows:
		return Windows
	}
	return Unknown
}

func agentRuntime(program string) bool {
	name := programName(program)
	switch name {
	case "node", "nodejs", "bun", "deno":
		return true
	}
	return strings.HasPrefix(name, "python")
}

func windowsPath(p string) bool {
	if strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') &&
		(p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
}

// DialectFor returns the dialect of program on goos.
func DialectFor(goos, program string) Dialect {
	return Target{GOOS: goos, Program: program}.Dialect()
}

// Path quotes path for d. A path that starts with a dash gets ./ in front, so
// that no program reads it as an option. A path that d cannot hold safely gives
// a refusal for the person and no text.
func Path(d Dialect, path string) (text, refusal string) {
	if strings.HasPrefix(path, "-") {
		path = "./" + path
	}
	if d == Windows && !bareWord(path, windowsBare) {
		path = forwardSlashes(path)
	}
	text, why := quote(d, path)
	if why != "" {
		return "", "The name " + why + ". tuios did not paste it. Rename the file, or type the path."
	}
	return text, ""
}

// Word quotes one word of a command line for d. Unlike Path, it keeps an
// empty word as an empty argument and a dash as it is. A word that d cannot
// hold safely gives the reason, as "holds a line break", and no text.
func Word(d Dialect, word string) (text, why string) {
	if word == "" {
		if d == Cmd || d == Windows {
			return `""`, ""
		}
		return "''", ""
	}
	if d == Windows && windowsPath(word) && !bareWord(word, windowsBare) {
		word = forwardSlashes(word)
	}
	return quote(d, word)
}

const (
	whyControl     = "holds a line break or a control character"
	whyDirection   = "holds hidden marks that change the direction of text, so it can look like another name"
	whyStopParsing = "is --%, and PowerShell reads it as a mark of its own in all quotes"
	whyUnknown     = "holds quotes or marks that shells read in different ways, and tuios does not know the shell in this pane"
)

const (
	posixBare   = "+:@%,="
	windowsBare = `\:`
	smartSingle = "‘’‚‛"
	smartDouble = "“”„"
)

func control(r rune) bool {
	return r < 0x20 || r >= 0x7f && r < 0xa0 || r == 0x2028 || r == 0x2029
}

func direction(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

func quote(d Dialect, s string) (text, why string) {
	if strings.ContainsFunc(s, control) {
		return "", whyControl
	}
	if d == Agent {
		return forAgent(s), ""
	}
	if strings.ContainsFunc(s, direction) {
		return "", whyDirection
	}
	if s == "--%" && (d == PowerShell || d == Windows || d == Unknown) {
		return "", whyStopParsing
	}
	switch d {
	case Cmd:
		return forCmd(s)
	case Windows:
		return forAnyWindowsShell(s)
	case Unknown:
		return forAnyShell(s)
	case Fish:
		if bareWord(s, posixBare) {
			return s, ""
		}
		return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'", ""
	case Nu:
		if bareWord(s, "") {
			return s, ""
		}
		if !strings.Contains(s, "'") {
			return "'" + s + "'", ""
		}
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`, ""
	case PowerShell:
		if bareWord(s, windowsBare) {
			return s, ""
		}
		return "'" + strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’",
			"‚", "‚‚", "‛", "‛‛").Replace(s) + "'", ""
	case Elvish:
		if bareWord(s, "") {
			return s, ""
		}
		return "'" + strings.ReplaceAll(s, "'", "''") + "'", ""
	case Csh:
		if bareWord(s, posixBare) {
			return s, ""
		}
		return "'" + strings.NewReplacer("'", `'\''`, "!", `'\!'`).Replace(s) + "'", ""
	}
	if bareWord(s, posixBare) {
		return s, ""
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'", ""
}

func forCmd(s string) (text, why string) {
	switch {
	case strings.Contains(s, `"`):
		return "", "holds a double quote, and cmd cannot take it"
	case strings.Count(s, "%") > 1:
		return "", "holds two % signs, and cmd replaces the text between them"
	case strings.Count(s, "!") > 1:
		return "", "holds two ! signs, and cmd can replace the text between them"
	case bareWord(s, windowsBare):
		return s, ""
	}
	return `"` + s + s[len(strings.TrimRight(s, `\`)):] + `"`, ""
}

func forAnyShell(s string) (text, why string) {
	switch {
	case bareWord(s, ""):
		return s, ""
	case !strings.ContainsAny(s, "'!"+smartSingle) && !fishEscape(s):
		return "'" + s + "'", ""
	case !strings.ContainsAny(s, "\"$`!\\"+smartDouble):
		return `"` + s + `"`, ""
	}
	return "", whyUnknown
}

func forAnyWindowsShell(s string) (text, why string) {
	switch {
	case bareWord(s, windowsBare):
		return s, ""
	case !strings.ContainsAny(s, "\"$`!\\"+smartDouble) && strings.Count(s, "%") < 2:
		return `"` + s + `"`, ""
	}
	return "", whyUnknown
}

func forwardSlashes(path string) string {
	if strings.HasPrefix(path, `\\?\`) || strings.HasPrefix(path, `\\.\`) {
		return path
	}
	return strings.ReplaceAll(path, `\`, "/")
}

func fishEscape(s string) bool {
	return strings.Contains(s, `\\`) || strings.HasSuffix(s, `\`)
}

func forAgent(s string) string {
	var shown strings.Builder
	for i, size := 0, 0; i < len(s); i += size {
		var r rune
		if r, size = utf8.DecodeRuneInString(s[i:]); direction(r) {
			shown.WriteString(`\u` + strconv.FormatInt(0x10000+int64(r), 16)[1:])
			continue
		}
		shown.WriteString(s[i : i+size])
	}
	s = shown.String()
	windows := windowsPath(s)
	switch {
	case bareWord(s, posixBare), windows && bareWord(s, windowsBare):
		return s
	case !strings.Contains(s, "'") && (windows || !fishEscape(s)):
		return "'" + s + "'"
	case !strings.ContainsAny(s, "\"$`") && !fishEscape(s[1:]):
		return `"` + s + `"`
	}
	return "'" + strings.NewReplacer("'", `'\''`, `\`, `'\\'`).Replace(s) + "'"
}

func bareWord(s, extra string) bool {
	if startsExpansion(s) {
		return false
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-", r) || strings.ContainsRune(extra, r) {
			continue
		}
		return false
	}
	return true
}

func startsExpansion(s string) bool {
	return s != "" && (s[0] == '%' || s[0] == '=')
}
