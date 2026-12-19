package shellinteg

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// WarmEnv names the file a warm shell reads its pane variables from. See
// Warm.
const WarmEnv = "TUIOS_WARM_ENV"

// NoMarksEnv tells the zsh and bash scripts to load the warm hook and leave
// the prompt marks off, for a warm shell with [shell] integration off. The
// scripts unset it.
const NoMarksEnv = "TUIOS_NO_MARKS"

// WarmKind names the shell a program path runs, for the shells that can be
// kept warm: "zsh", "bash", "fish", or "" for any other.
func WarmKind(path string) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	switch name := strings.TrimPrefix(filepath.Base(path), "-"); name {
	case "bash", "zsh", "fish":
		return name
	}
	return ""
}

// Warm turns cmd, a shell command built the way a pane's shell is built, into
// the command of a warm shell: a shell started ahead of time that reads its
// pane variables from envFile once a pane takes it. The shell's warm hook
// reads the file on SIGUSR2 (zsh, fish) or in its DEBUG trap (bash), before its next prompt, or before its first
// command. It reports false for a shell it cannot set up, and cmd is then
// unchanged.
//
// A zsh or bash started without the shell integration gets it, with
// NoMarksEnv set, because the hook rides on the same start-up files. The
// shell then starts the way it would have, with no prompt marks.
func Warm(cmd *exec.Cmd, envFile string) bool {
	kind := WarmKind(cmd.Path)
	if kind == "" || len(cmd.Args) == 0 {
		return false
	}
	dir, err := Dir()
	if err != nil {
		return false
	}
	env := slices.Clone(cmd.Env)
	args := slices.Clone(cmd.Args)
	switch kind {
	case "zsh":
		if !slices.Contains(env, "ZDOTDIR="+filepath.Join(dir, "zsh")) {
			_, shimmed, ok := Setup(cmd.Path, env)
			if !ok {
				return false
			}
			env = append(shimmed, NoMarksEnv+"=1")
		}
	case "bash":
		if !slices.Contains(args[1:], "--rcfile") {
			login := false
			if i := slices.Index(args[1:], "-l"); i >= 0 {
				args = slices.Delete(args, i+1, i+2)
				login = true
			}
			args = slices.Insert(args, 1, "--rcfile", filepath.Join(dir, "bash", "tuios.bash"))
			env = append(env, NoMarksEnv+"=1")
			if login {
				env = append(env, BashLoginEnv+"=1")
			}
		}
	case "fish":
		args = append(args, "-C", "source "+fishWord(filepath.Join(dir, "fish", "warm.fish")))
	}
	cmd.Args = args
	cmd.Env = append(env, WarmEnv+"="+envFile)
	return true
}

// WarmScript is the file a warm shell of the given kind reads when a pane
// takes it: set gives the variables to export, as KEY=VALUE, and unset the
// names to remove. A name that is not a plain shell name is skipped.
func WarmScript(kind string, set, unset []string) []byte {
	var b strings.Builder
	for _, kv := range set {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !shellName(k) {
			continue
		}
		switch kind {
		case "fish":
			fmt.Fprintf(&b, "set -gx %s %s\n", k, fishWord(v))
		case "zsh":
			fmt.Fprintf(&b, "typeset -gx %s=%s\n", k, posixWord(v))
		default:
			fmt.Fprintf(&b, "export %s=%s\n", k, posixWord(v))
		}
	}
	for _, k := range unset {
		if !shellName(k) {
			continue
		}
		if kind == "fish" {
			fmt.Fprintf(&b, "set -e %s\n", k)
		} else {
			fmt.Fprintf(&b, "unset %s\n", k)
		}
	}
	return []byte(b.String())
}

func shellName(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

func posixWord(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func fishWord(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}

// WarmStartupFiles lists the startup files that a shell of kind reads, for
// the environment env: .bashrc, .bash_profile, .bash_login and .profile for
// bash, .zshenv, .zprofile, .zshrc and .zlogin for zsh, and config.fish and
// conf.d/*.fish for fish. A file that a startup file sources is not in the
// list.
func WarmStartupFiles(kind string, env []string) []string {
	get := func(name string) string {
		for i := len(env) - 1; i >= 0; i-- {
			if v, ok := strings.CutPrefix(env[i], name+"="); ok {
				return v
			}
		}
		return ""
	}
	home := get("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	var files []string
	in := func(dir string, names ...string) {
		if dir == "" {
			return
		}
		for _, n := range names {
			files = append(files, filepath.Join(dir, n))
		}
	}
	switch kind {
	case "bash":
		in(home, ".bashrc", ".bash_profile", ".bash_login", ".profile")
	case "zsh":
		dirs := []string{get(ZDOTDIREnv), get("ZDOTDIR"), home}
		seen := map[string]bool{}
		for _, d := range dirs {
			if d == "" || seen[d] {
				continue
			}
			seen[d] = true
			in(d, ".zshenv", ".zprofile", ".zshrc", ".zlogin")
		}
	case "fish":
		conf := get("XDG_CONFIG_HOME")
		if conf == "" && home != "" {
			conf = filepath.Join(home, ".config")
		}
		if conf == "" {
			break
		}
		fish := filepath.Join(conf, "fish")
		in(fish, "config.fish")
		more, _ := filepath.Glob(filepath.Join(fish, "conf.d", "*.fish"))
		files = append(files, more...)
	}
	return files
}
