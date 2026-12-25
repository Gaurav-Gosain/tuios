package glint

import "strings"

// ByName returns the language a name or alias names, as a Markdown fence
// names it: "go", "ts", "py", "shell". It ignores case and returns the zero
// Lang for an unknown name.
func ByName(name string) Lang {
	if name == "" || len(name) > 32 {
		return 0
	}
	var buf [32]byte
	n := copy(buf[:], name)
	for i := 0; i < n; i++ {
		if buf[i] >= 'A' && buf[i] <= 'Z' {
			buf[i] += 'a' - 'A'
		}
	}
	key := string(buf[:n])
	for i := 1; i < len(langs); i++ {
		if langs[i].name == key || hasWord(langs[i].aliases, key) {
			return Lang(i)
		}
	}
	if l := byExt(key); l != 0 {
		return l
	}
	return 0
}

// Detect returns the language of a file from its name and its first line.
// It reads the file name, then the extension, then a shebang, then marks in
// the first line. It returns the zero Lang when it finds none.
func Detect(name, firstLine string) Lang {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	if l := byFileName(name); l != 0 {
		return l
	}
	if hasAt(name, 0, "Dockerfile.") || hasAt(name, 0, "Containerfile.") {
		return langDocker
	}
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		var buf [16]byte
		ext := name[dot+1:]
		if len(ext) <= len(buf) {
			n := copy(buf[:], ext)
			for i := 0; i < n; i++ {
				if buf[i] >= 'A' && buf[i] <= 'Z' {
					buf[i] += 'a' - 'A'
				}
			}
			if l := byExt(string(buf[:n])); l != 0 {
				return l
			}
		}
	}
	return byFirstLine(firstLine)
}

func byExt(ext string) Lang {
	for i := 1; i < len(langs); i++ {
		if hasWord(langs[i].exts, ext) {
			return Lang(i)
		}
	}
	return 0
}

func byFileName(name string) Lang {
	for i := 1; i < len(langs); i++ {
		if hasWord(langs[i].files, name) {
			return Lang(i)
		}
	}
	return 0
}

func byFirstLine(line string) Lang {
	if strings.HasPrefix(line, "#!") {
		return byShebang(line[2:])
	}
	if strings.HasPrefix(line, "<?xml") {
		return langXML
	}
	if hasFold(line, "<!doctype html") || hasFold(line, "<html") {
		return langHTML
	}
	return 0
}

func byShebang(s string) Lang {
	s = strings.TrimSpace(s)
	prog, rest, _ := strings.Cut(s, " ")
	if i := strings.LastIndexByte(prog, '/'); i >= 0 {
		prog = prog[i+1:]
	}
	if prog == "env" {
		rest = strings.TrimSpace(rest)
		for strings.HasPrefix(rest, "-") {
			_, rest, _ = strings.Cut(rest, " ")
			rest = strings.TrimSpace(rest)
		}
		prog, _, _ = strings.Cut(rest, " ")
	}
	return byProgram(prog)
}

// Shebangs and shell redirections share the same interpreter names.
var interpreters = [...]struct {
	names string
	lang  Lang
}{
	{"make gmake", langMake},
	{"sed gsed", langSed},
	{"sh bash dash ksh mksh ash", langBash},
	{"python pypy", langPython},
	{"node nodejs", langJavaScript},
	{"deno bun ts-node tsx", langTypeScript},
	{"ruby jruby rbx", langRuby},
	{"escript", langErlang},
	{"Rscript", langR},
	{"awk gawk mawk nawk", langAwk},
	{"tclsh wish", langTcl},
	{"pwsh", langPowerShell},
	{"lua luajit", langLua},
}

func byProgram(prog string) Lang {
	for len(prog) > 0 && (isDigit(prog[len(prog)-1]) || prog[len(prog)-1] == '.') {
		prog = prog[:len(prog)-1]
	}
	for _, l := range [...]Lang{langZsh, langFish, langPerl, langElixir, langJulia, langPHP, langGroovy} {
		if langs[l].name == prog {
			return l
		}
	}
	for _, p := range interpreters {
		if hasWord(p.names, prog) {
			return p.lang
		}
	}
	return 0
}
