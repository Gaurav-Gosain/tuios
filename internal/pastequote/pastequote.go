// Package pastequote quotes a file path or a word so that the shell or
// program in a pane reads it back as one word.
package pastequote

import "strings"

// Dialect is the quoting rule of a program that reads typed text.
type Dialect int

const (
	POSIX Dialect = iota
	Unknown
	Fish
	Nu
	Doubled
	Cmd
	Csh
)

// DialectOf returns the dialect of a program name or path, as "fish" or
// "/usr/bin/bash".
func DialectOf(program string) Dialect {
	program = strings.ToLower(program[strings.LastIndexAny(program, `/\`)+1:])
	switch strings.TrimSuffix(strings.TrimPrefix(program, "-"), ".exe") {
	case "fish":
		return Fish
	case "nu", "nushell":
		return Nu
	case "pwsh", "powershell", "elvish":
		return Doubled
	case "cmd":
		return Cmd
	case "csh", "tcsh":
		return Csh
	case "sh", "bash", "rbash", "zsh", "dash", "ksh", "ksh93", "mksh", "lksh",
		"oksh", "loksh", "pdksh", "posh", "yash", "ash", "hush":
		return POSIX
	}
	return Unknown
}

const refusalControl = "The name holds a line break or a control character. tuios does not paste it."

// Path quotes path for d. A path that d cannot hold safely gives a refusal
// and no text.
func Path(d Dialect, path string) (text, refusal string) {
	for _, r := range path {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == ' ' || r == ' ' {
			return "", refusalControl
		}
	}
	switch d {
	case Fish:
		if bareWord(path, posixBare) {
			return path, ""
		}
		return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(path) + "'", ""
	case Nu:
		if bareWord(path, "") {
			return path, ""
		}
		if !strings.Contains(path, "'") {
			return "'" + path + "'", ""
		}
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`, ""
	case Doubled:
		if bareWord(path, "") {
			return path, ""
		}
		return "'" + strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’",
			"‚", "‚‚", "‛", "‛‛").Replace(path) + "'", ""
	case Cmd:
		if strings.ContainsAny(path, `"%`) {
			return "", "The name holds a \" or a %. cmd cannot take it in quotes. tuios does not paste it."
		}
		if bareWord(path, `\:`) {
			return path, ""
		}
		return `"` + path + `"`, ""
	case Unknown:
		if !IsWindowsPath(path) {
			return forAnyShell(path)
		}
	case Csh:
		if strings.ContainsRune(path, '!') {
			return "", "The name holds a !. csh expands it in quotes too. tuios does not paste it."
		}
	}
	return Text(path), ""
}

// ForProgram quotes path for the program in a pane on goos, as the paste of
// a file does.
func ForProgram(goos, program, path string) (text, refusal string) {
	return Path(DialectFor(goos, program), path)
}

// DialectFor returns the dialect of program on goos. On Windows an unknown
// program gets PowerShell quoting. Off Windows, cmd counts as unknown.
func DialectFor(goos, program string) Dialect {
	d := DialectOf(program)
	switch {
	case goos == "windows" && d == Unknown:
		return Doubled
	case goos != "windows" && d == Cmd:
		return Unknown
	}
	return d
}

// Word quotes one word of a command line for d. Unlike Path, it keeps an
// empty word as an empty argument.
func Word(d Dialect, word string) (text, refusal string) {
	if word == "" {
		if d == Cmd {
			return `""`, ""
		}
		return "''", ""
	}
	return Path(d, word)
}

const refusalUnknown = "The name holds quotes or a backslash that shells read in different ways. tuios does not know the program in this pane and does not paste it."

func forAnyShell(path string) (text, refusal string) {
	if bareWord(path, "") {
		return path, ""
	}
	if !strings.Contains(path, "'") && !strings.Contains(path, `\\`) && !strings.HasSuffix(path, `\`) {
		return "'" + path + "'", ""
	}
	if !strings.ContainsAny(path, "$`!") {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`, ""
	}
	return "", refusalUnknown
}

const posixBare = "+:@%,="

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

// Text quotes path for a POSIX shell, or in double quotes for a Windows
// path.
func Text(path string) string {
	windows := IsWindowsPath(path)
	extra := "/._-+:@%,="
	if windows {
		extra += "\\"
	}
	for _, r := range path {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(extra, r) {
			continue
		}
		if windows {
			return `"` + path + `"`
		}
		return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	}
	if startsExpansion(path) {
		return "'" + path + "'"
	}
	return path
}

// IsWindowsPath reports whether path starts with a drive letter.
func IsWindowsPath(path string) bool {
	return len(path) >= 3 && path[1] == ':' && (path[2] == '\\' || path[2] == '/') &&
		(path[0] >= 'a' && path[0] <= 'z' || path[0] >= 'A' && path[0] <= 'Z')
}
