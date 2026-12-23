// Package direnv reads .tuios-env files: variables a new shell pane gets
// from its folder and the folders above it, up to the home folder.
//
// A file is project content, so it is used only after the person approves
// its exact bytes. The approval stores the path, the SHA-256 and the bytes
// themselves; any change to the file cancels it. The file is read once per
// check, from a descriptor opened without following a symbolic link, so the
// bytes that are compared are the bytes that are parsed.
package direnv

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/tape/trust"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

// FileName is the base name of a folder's variables file.
const FileName = ".tuios-env"

// MaxSize bounds the bytes read from one file.
const MaxSize = 64 << 10

// Var is one variable a file sets.
type Var struct {
	Name, Value string
}

// Problem is a line of a file that sets nothing, or a value that may not
// be what the author meant.
type Problem struct {
	Line int
	Text string
}

func (p Problem) String() string { return "line " + strconv.Itoa(p.Line) + ": " + p.Text }

// File is one .tuios-env file as read from disk. Reason is set when the
// file cannot be used at all; Content and Hash are then empty.
type File struct {
	Path    string
	Content []byte
	Hash    string
	Reason  string
}

var refusedNames = []string{
	"ZDOTDIR", "BASH_ENV", "ENV", "PROMPT_COMMAND", "SHELLOPTS", "BASHOPTS",
	"LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "XDG_CONFIG_HOME",
}

var refusedPrefixes = []string{"DYLD_", "TUIOS_", "HERDR_"}

// Refused reports whether a file may not set name.
func Refused(name string) bool {
	if slices.Contains(refusedNames, name) {
		return true
	}
	for _, p := range refusedPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// Parse reads NAME=value lines. Blank lines and lines that start with #
// are skipped, and an "export " before the name is allowed. A value in
// single quotes is taken as written. Elsewhere ${NAME} is replaced with
// lookup(NAME), the daemon's own variable. Nothing is run: $( ) and
// backquotes stay as text. A later line for the same name wins.
func Parse(data []byte, lookup func(string) (string, bool)) ([]Var, []Problem) {
	var vars []Var
	var problems []Problem
	for i, line := range strings.Split(string(data), "\n") {
		n := i + 1
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || line[0] == '#' {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || !validName(name) {
			problems = append(problems, Problem{n, "this line is not NAME=value. It sets nothing"})
			continue
		}
		if Refused(name) {
			problems = append(problems, Problem{n, name + " changes how a shell starts or which pane it is. tuios does not set it"})
			continue
		}
		value = strings.TrimSpace(value)
		if strings.ContainsRune(value, 0) {
			problems = append(problems, Problem{n, name + " holds a NUL byte. It sets nothing"})
			continue
		}
		switch {
		case len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'':
			value = value[1 : len(value)-1]
		default:
			if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
				value = value[1 : len(value)-1]
			}
			if strings.Contains(value, "$(") || strings.ContainsRune(value, '`') {
				problems = append(problems, Problem{n, name + " has $( ) or a backquote. tuios does not run it. The value keeps the text"})
			}
			value = expand(value, lookup)
		}
		vars = sortx.DeleteFunc(vars, func(v Var) bool { return v.Name == name })
		vars = append(vars, Var{name, value})
	}
	return vars, problems
}

func expand(s string, lookup func(string) (string, bool)) string {
	if !strings.Contains(s, "${") {
		return s
	}
	var b strings.Builder
	for {
		at := strings.Index(s, "${")
		if at < 0 {
			break
		}
		end := strings.IndexByte(s[at:], '}')
		if end < 0 || !validName(s[at+2:at+end]) {
			b.WriteString(s[:at+2])
			s = s[at+2:]
			continue
		}
		b.WriteString(s[:at])
		if lookup != nil {
			v, _ := lookup(s[at+2 : at+end])
			b.WriteString(v)
		}
		s = s[at+end+1:]
	}
	b.WriteString(s)
	return b.String()
}

// Find lists the .tuios-env paths from dir up to home, nearest first. It
// stops at home, or at the root for a folder outside home. A path is
// listed when something exists there. Read says whether it can be used.
func Find(dir, home string) []string {
	if dir == "" {
		return nil
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dir = filepath.Clean(dir)
	if home != "" {
		home = filepath.Clean(home)
	}
	var out []string
	for {
		p := filepath.Join(dir, FileName)
		if _, err := os.Lstat(p); err == nil {
			out = append(out, p)
		}
		up := filepath.Dir(dir)
		if dir == home || up == dir {
			return out
		}
		dir = up
	}
}

// Read opens path once, without following a symbolic link, checks it is a
// regular file the person owns that only they can write, and reads at most
// MaxSize bytes.
func Read(path string) File {
	f := File{Path: path}
	if fi, err := os.Lstat(path); err != nil {
		f.Reason = "it cannot be read"
		return f
	} else if fi.Mode()&os.ModeSymlink != 0 {
		f.Reason = "it is a symbolic link"
		return f
	}
	fd, err := openNoFollow(path)
	if err != nil {
		f.Reason = "it cannot be read"
		return f
	}
	defer func() { _ = fd.Close() }()
	info, err := fd.Stat()
	if err != nil {
		f.Reason = "it cannot be read"
		return f
	}
	if why, ok := trust.Hygiene(info); !ok {
		f.Reason = "it is " + why
		return f
	}
	data, err := io.ReadAll(io.LimitReader(fd, MaxSize+1))
	if err != nil {
		f.Reason = "it cannot be read"
		return f
	}
	if len(data) > MaxSize {
		f.Reason = "it is larger than " + units.Bytes(MaxSize)
		return f
	}
	sum := sha256.Sum256(data)
	f.Content, f.Hash = data, hex.EncodeToString(sum[:])
	return f
}

// Visible shows every byte of a line: control bytes, invalid UTF-8 and
// the format characters that reorder or hide text become escapes, so the
// panel cannot show text that differs from the file.
func Visible(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n <= 1:
			fmt.Fprintf(&b, "\\x%02x", s[i])
		case r == '\t':
			b.WriteString("    ")
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			fmt.Fprintf(&b, "\\x%02x", r)
		case r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0xfeff:
			fmt.Fprintf(&b, "\\u%04x", r)
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}
