package harness

import (
	"errors"
	"slices"
	"strings"
)

// Resume is how a conversation of this harness is reopened in a new process:
// the command line that continues the conversation a hook named, with
// {session_id} where the id goes. Claude Code's is
//
//	argv = ["claude", "--resume", "{session_id}"]
//
// It is what brings an agent's conversation back after a daemon restart. The
// process that held the conversation does not survive the restart, so this
// starts a new one on the same conversation.
//
// The command is typed into the pane's shell, so every token is held to a
// character set that means the same thing, unquoted, to every shell tuios runs
// (sh, bash, zsh, fish, PowerShell and cmd): letters, digits and _ . / : = + -.
// A token that needs quoting is refused when the manifest loads, and an id that
// does not fit is refused when the command is built. That is what keeps a
// reported id from ever being read by a shell as anything but one argument.
type Resume struct {
	harness string
	// Argv is the command line, one token per element. At least one token must
	// hold {session_id}; it may be a whole token or part of one, as in
	// "--resume={session_id}".
	Argv []string `toml:"argv"`
	// Source is where the command came from, in words.
	Source string `toml:"source"`

	// KeepFlags and KeepOptions are the flags of the command line the person
	// started the harness with that a resume carries over: a flag on its own
	// (--dangerously-skip-permissions), and an option that takes one value
	// (--model, --permission-mode). Everything else on that command line is
	// left behind, a prompt, a one-shot flag such as --print and the
	// harness's own resume flag included. An allow list rather than a deny
	// list, because a flag tuios does not know may start a second
	// conversation or run a prompt again.
	KeepFlags   []string `toml:"keep_flags"`
	KeepOptions []string `toml:"keep_options"`
	// KeepLists are the options that take every argument up to the next flag
	// (Claude Code's --disallowedTools Agent Task). A list is kept whole or
	// not at all: a part of it can allow more than the person did.
	KeepLists []string `toml:"keep_lists"`
	// Leave are the flags that belong to one run: a prompt, a print mode, or
	// the choice of a conversation. A resume leaves them behind, and nobody
	// is told that it did.
	Leave []string `toml:"leave"`
	// LeaveOptions take a value even when it looks like another flag.
	LeaveOptions []string `toml:"leave_options"`
	// KeepRisky marks the kept flags that turn off approvals or sandboxing:
	// a name from KeepFlags, a name from KeepOptions (any value), or
	// name=value for one value of an option (--permission-mode=
	// bypassPermissions). A resume that carries one names it wherever the
	// command is shown, and is never typed without the person.
	KeepRisky []string `toml:"keep_risky"`
	// KeepSource is where the flag names came from, in words.
	KeepSource string `toml:"keep_source"`
	// Continue are the flags that start the harness on its most recent
	// conversation in the folder without naming it (claude --continue). The
	// daemon reads them off an agent's command line to find the transcript a
	// hookless agent goes on writing to (see Registry.Continues).
	Continue []string `toml:"continue"`
}

// ResumePlaceholder is the token part a resume command's session id replaces.
const ResumePlaceholder = "{session_id}"

const maxResumeTokens = 16

const (
	maxKeptTokens = 16
	maxKeepNames  = 64

	maxLaunchTokens = 256
	maxLaunchBytes  = 64 << 10
	maxLeftName     = 40
	maxLeftNames    = 12
)

// MaxResumeSessionID bounds an id a resume command takes. It matches the limit
// set-agent-state and set-agent-session put on a reported id.
const MaxResumeSessionID = 256

func resumeTokenByte(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	}
	return strings.IndexByte("_./:=+-", b) >= 0
}

func safeResumeToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !resumeTokenByte(s[i]) {
			return false
		}
	}
	return true
}

// ValidResumeSessionID reports whether id can be put into a resume command:
// non-empty, at most MaxResumeSessionID bytes, not starting with "-" (which a
// harness would read as a flag), and only the characters a token may hold,
// without "=" and "+". Every harness tuios resumes uses a uuid or a short
// token, which fits.
func ValidResumeSessionID(id string) bool {
	if id == "" || len(id) > MaxResumeSessionID || id[0] == '-' {
		return false
	}
	if strings.ContainsAny(id, "=+") {
		return false
	}
	return safeResumeToken(id)
}

func (r *Resume) normalize() error {
	r.Source = strings.TrimSpace(r.Source)
	if len(r.Argv) == 0 {
		return nil
	}
	if len(r.Argv) > maxResumeTokens {
		return errorf("argv has %d tokens, limit %d", len(r.Argv), maxResumeTokens)
	}
	if strings.Contains(r.Argv[0], ResumePlaceholder) {
		return errors.New("argv[0] is the program and cannot hold " + ResumePlaceholder)
	}
	holds := false
	for i, tok := range r.Argv {
		if strings.Contains(tok, ResumePlaceholder) {
			holds = true
		}
		rest := strings.ReplaceAll(tok, ResumePlaceholder, "")
		if tok != "" && rest == "" {
			continue
		}
		if !safeResumeToken(rest) {
			return errorf("argv token %d %q: a token may hold only letters, digits, _ . / : = + - and %s, so every shell reads it unquoted", i, tok, ResumePlaceholder)
		}
	}
	if !holds {
		return errors.New("argv does not hold " + ResumePlaceholder + ", so it would not name the conversation")
	}
	r.KeepSource = strings.TrimSpace(r.KeepSource)
	if n := len(r.KeepFlags) + len(r.KeepOptions) + len(r.KeepLists); n > maxKeepNames {
		return errorf("keep_flags and keep_options name %d flags, limit %d", n, maxKeepNames)
	}
	seen := map[string]bool{}
	for _, name := range slices.Concat(r.KeepFlags, r.KeepOptions, r.KeepLists) {
		if err := r.checkKeepName(name, seen); err != nil {
			return err
		}
	}
	for _, mark := range r.KeepRisky {
		name, value, withValue := strings.Cut(mark, "=")
		switch {
		case withValue && (!slices.Contains(r.KeepOptions, name) || !keptValue(value)):
			return errorf("keep_risky %q: %s is not in keep_options, or the value is not one plain token", mark, name)
		case !withValue && !seen[name]:
			return errorf("keep_risky %q is not in keep_flags or keep_options", mark)
		}
	}
	return nil
}

func (r *Resume) checkKeepName(name string, seen map[string]bool) error {
	if len(name) < 2 || name[0] != '-' || name == "--" || strings.Contains(name, "=") || !safeResumeToken(name) {
		return errorf("kept flag %q: a flag is - or -- and then letters, digits and _ . / : + -", name)
	}
	if seen[name] {
		return errorf("kept flag %q is listed twice", name)
	}
	seen[name] = true
	for _, tok := range r.Argv {
		if flag, _, _ := strings.Cut(tok, "="); flag == name {
			return errorf("kept flag %q is the resume command's own flag", name)
		}
	}
	return nil
}

func keptValue(v string) bool {
	return v != "" && len(v) <= MaxResumeSessionID && v[0] != '-' && safeResumeToken(v)
}

// Keep returns the flags of argv this block carries over, in order, each
// option as two tokens (--model opus, whether it was written --model=opus or
// not). An option whose value a shell would not read as itself is left out.
// Reading stops at "--", after which everything is an argument. nil when
// nothing is kept.
func (r *Resume) Keep(argv []string) []string {
	kept, _ := r.readOptions(argv, r.KeepOptions, true)
	return kept
}

// ShellOptions returns the shell-safe options and the names left out.
func (r *Resume) ShellOptions(argv []string) (kept, left []string) {
	return r.readOptions(argv, r.KeepOptions, true)
}

// LaunchOptions returns the options to pass on a resume and the names of
// omitted options. After the first unknown option nothing is kept, since its
// values can look like options, and each option that follows is named.
func (m *Manifest) LaunchOptions(argv []string) (kept, left []string) {
	r, l := &m.Resume, &m.Launch
	options := slices.Concat(r.KeepOptions, []string{l.ModelFlag, l.EffortFlag, l.PermissionFlag, l.AddDirFlag})
	for _, flag := range l.PermissionFlags {
		options = append(options, flag)
	}
	if len(l.TrustArgs) > 1 && !strings.Contains(l.TrustArgs[0], "=") {
		options = append(options, l.TrustArgs[0])
	}
	return r.readOptions(argv, options, false)
}

func (r *Resume) resumeOption(name string) bool {
	for i, tok := range r.Argv {
		if i > 0 && (tok == name || strings.HasPrefix(tok, name+"=")) {
			return true
		}
	}
	return false
}

func (r *Resume) readOptions(argv, options []string, shell bool) (kept, left []string) {
	limit := maxLaunchTokens
	if shell {
		limit = maxKeptTokens
	}
	size := 0
	for i := 0; i < len(argv); {
		start, tok := i, argv[i]
		i++
		if tok == "--" {
			break
		}
		if len(tok) < 2 || tok[0] != '-' {
			continue
		}
		name, value, inline := strings.Cut(tok, "=")
		list := slices.Contains(r.KeepLists, name)
		switch {
		case slices.Contains(r.Leave, tok), slices.Contains(r.Continue, tok):
			continue
		case slices.Contains(r.LeaveOptions, name), r.resumeOption(name):
			if !inline && i < len(argv) {
				if argv[i] == "--" {
					return kept, left
				}
				i++
			}
			continue
		case slices.Contains(r.KeepFlags, tok):
		case list, slices.Contains(options, name):
			if !inline {
				if i == len(argv) || argv[i] == "--" {
					return kept, append(left, name)
				}
				value = argv[i]
				i++
				if list {
					for i < len(argv) && !strings.HasPrefix(argv[i], "-") {
						i++
					}
				}
			}
			known := resumeValue(r.harness, name, value)
			if list && !inline {
				for _, more := range argv[start+1 : i][1:] {
					known = known && isToolList(name) && resumeValue(r.harness, name, more)
				}
			}
			if !known {
				left = append(left, name)
				continue
			}
		default:
			return kept, r.nameRest(argv[start:], left)
		}
		part := argv[start:i]
		if shell && inline {
			part = []string{name, value}
		}
		for _, a := range part {
			size += len(a)
		}
		if len(kept)+len(part) > limit || size > maxLaunchBytes ||
			shell && slices.ContainsFunc(part[1:], func(v string) bool { return !keptValue(v) }) {
			left = append(left, name)
			continue
		}
		kept = append(kept, part...)
	}
	return kept, left
}

func (r *Resume) nameRest(argv, left []string) []string {
	for i, tok := range argv {
		if tok == "--" {
			break
		}
		name, _, _ := strings.Cut(tok, "=")
		if i > 0 && (slices.Contains(r.Leave, tok) || slices.Contains(r.Continue, tok) || slices.Contains(r.LeaveOptions, name) || r.resumeOption(name)) {
			continue
		}
		if label := OptionName(name); label != "" && !slices.Contains(left, label) && len(left) < maxLeftNames {
			left = append(left, label)
		}
	}
	return left
}

// RiskyOptions returns the options of kept, the output of LaunchOptions, that
// turn off approvals or sandboxing, each as it is typed.
func (m *Manifest) RiskyOptions(kept []string) []string {
	out := m.Resume.Risky(kept)
	for i, tok := range kept {
		name, value, inline := strings.Cut(tok, "=")
		if !inline && i+1 < len(kept) {
			value = kept[i+1]
		}
		if !slices.Contains(m.Launch.RiskyPermissions, value) {
			continue
		}
		flag := m.Launch.PermissionFlag
		if f, ok := m.Launch.PermissionFlags[value]; ok {
			flag = f
		}
		if show := name + " " + value; name == flag && flag != "" && !slices.Contains(out, show) {
			out = append(out, show)
		}
	}
	return out
}

// Risky returns the flags of kept, the output of Keep or of
// Manifest.LaunchOptions, that KeepRisky marks, each as it is typed: "--yolo"
// or "--sandbox danger-full-access".
func (r *Resume) Risky(kept []string) []string {
	var out []string
	for i := 0; i < len(kept); i++ {
		name, value, inline := strings.Cut(kept[i], "=")
		show := name
		if slices.Contains(r.KeepOptions, name) && (inline || i+1 < len(kept)) {
			if !inline {
				i++
				value = kept[i]
			}
			show += " " + value
			if slices.Contains(r.KeepRisky, name+"="+value) {
				out = append(out, show)
				continue
			}
		}
		if slices.Contains(r.KeepRisky, name) {
			out = append(out, show)
		}
	}
	return out
}
