package harness

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Launch is how a new agent of this harness is started with a choice the
// person made: the model, the effort and the permission mode, each as the
// flag the harness takes and the values it accepts. Claude Code's is
//
//	model_flag      = "--model"
//	models          = ["fable", "opus", "sonnet", "haiku"]
//	effort_flag     = "--effort"
//	efforts         = ["low", "medium", "high", "xhigh", "max"]
//	permission_flag = "--permission-mode"
//	permissions     = ["manual", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"]
//	risky_permissions = ["bypassPermissions"]
//
// A harness with no table, or no flag for an option, takes no such choice:
// start-agent refuses it by name rather than guess a flag.
//
// It also says how to ask the harness whether it is signed in, for the New
// agent sheet: SignedInArgs is run on the harness's own program, never on a
// program the manifest names, and its output is read only for the match.
type Launch struct {
	// ModelFlag takes a model name. Models are names to suggest; any other
	// name that is one plain word is passed too, since a harness learns new
	// models faster than a manifest does.
	ModelFlag string   `toml:"model_flag"`
	Models    []string `toml:"models"`
	// EffortFlag takes one of Efforts. With EffortKey the argument is key=value.
	EffortKey  string   `toml:"effort_key"`
	EffortFlag string   `toml:"effort_flag"`
	Efforts    []string `toml:"efforts"`
	// PermissionFlag takes one of Permissions. RiskyPermissions are the
	// ones that turn approvals off, shown with a warning and never chosen
	// for the person. DefaultPermission is the mode the harness uses with
	// no flag, so a choice of it passes no flag.
	// PermissionFlags overrides PermissionFlag for individual modes.
	PermissionFlags   map[string]string `toml:"permission_flags"`
	PermissionFlag    string            `toml:"permission_flag"`
	Permissions       []string          `toml:"permissions"`
	RiskyPermissions  []string          `toml:"risky_permissions"`
	DefaultPermission string            `toml:"default_permission"`
	// SignedInArgs are the arguments that make the harness say whether it
	// is signed in, and SignedInMatch the pattern its output matches when it
	// is. Both or neither.
	SignedInArgs  []string `toml:"signed_in_args"`
	SignedInMatch string   `toml:"signed_in_match"`
	// AddDirFlag gives the harness one more directory it may work in, once
	// per directory (Claude Code's --add-dir). A start-agent preset's
	// add_dirs go through it; a harness without one refuses them.
	AddDirFlag string `toml:"add_dir_flag"`
	// TrustArgs start the harness with one folder trusted, for that launch
	// alone: the harness writes nothing. One of them holds "{path}", in double
	// quotes, once. TrustArgs passes the folder there. Never name an argument
	// here that also turns off approvals, a sandbox or the review of hooks.
	TrustArgs []string `toml:"trust_args"`
	// TrustFlagOnce says the harness reads the flag of TrustArgs one time, so
	// a launch that already passes that flag gets no TrustArgs.
	TrustFlagOnce bool `toml:"trust_flag_once"`
	// Source is where the flags and values came from, in words.
	Source string `toml:"source"`

	signedIn *compiledRegex
}

const launchValueMax = 128

// LaunchValueOK reports whether v can follow a launch flag as one argument:
// not empty, not a flag itself, no space or control character, and short.
// The argv is exec'd with no shell, so this is about what the harness reads,
// not about quoting.
func LaunchValueOK(v string) bool {
	if v == "" || len(v) > launchValueMax || v[0] == '-' {
		return false
	}
	return !strings.ContainsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

func (l *Launch) normalize() error {
	l.Source = strings.TrimSpace(l.Source)
	type launchFlag struct{ name, flag string }
	flags := []launchFlag{{"model_flag", l.ModelFlag}, {"effort_flag", l.EffortFlag}, {"permission_flag", l.PermissionFlag}, {"add_dir_flag", l.AddDirFlag}}
	for mode, flag := range l.PermissionFlags {
		if !slices.Contains(l.Permissions, mode) || flag == "" {
			return errorf("permission_flags needs a listed permission and a flag for %q", mode)
		}
		flags = append(flags, launchFlag{"permission_flags", flag})
	}
	for _, f := range flags {
		if f.flag != "" && (len(f.flag) < 2 || f.flag[0] != '-' || strings.Contains(f.flag, "=") || !safeResumeToken(f.flag)) {
			return errorf("%s %q: a flag is - or -- and then letters, digits and _ . / : + -", f.name, f.flag)
		}
	}
	for _, list := range []struct {
		name, flag string
		values     []string
	}{{"models", l.ModelFlag, l.Models}, {"efforts", l.EffortFlag, l.Efforts}, {"permissions", l.PermissionFlag, l.Permissions}} {
		if len(list.values) > 0 && list.flag == "" {
			return errorf("%s are listed with no flag to pass them", list.name)
		}
		if len(list.values) > 32 {
			return errorf("%s list %d values, limit 32", list.name, len(list.values))
		}
		for _, v := range list.values {
			if !LaunchValueOK(v) {
				return errorf("%s value %q: one word, not starting with -", list.name, v)
			}
		}
	}
	if l.EffortKey != "" && (l.EffortFlag == "" || !LaunchValueOK(l.EffortKey) || !safeResumeToken(l.EffortKey) || strings.Contains(l.EffortKey, "=")) {
		return errorf("effort_key %q needs a valid key and an effort_flag", l.EffortKey)
	}
	if l.EffortFlag != "" && len(l.Efforts) == 0 {
		return errorf("effort_flag %q lists no efforts", l.EffortFlag)
	}
	if l.PermissionFlag != "" && len(l.Permissions) == 0 {
		return errorf("permission_flag %q lists no permissions", l.PermissionFlag)
	}
	for _, p := range l.RiskyPermissions {
		if !slices.Contains(l.Permissions, p) {
			return errorf("risky_permissions %q is not in permissions", p)
		}
	}
	if l.DefaultPermission != "" && !slices.Contains(l.Permissions, l.DefaultPermission) {
		return errorf("default_permission %q is not in permissions", l.DefaultPermission)
	}
	if slices.Contains(l.RiskyPermissions, l.DefaultPermission) && l.DefaultPermission != "" {
		return errorf("default_permission %q is a risky one", l.DefaultPermission)
	}
	if err := l.checkTrustArgs(); err != nil {
		return err
	}
	if (len(l.SignedInArgs) == 0) != (l.SignedInMatch == "") {
		return errorf("signed_in_args and signed_in_match go together")
	}
	if len(l.SignedInArgs) > 8 {
		return errorf("signed_in_args has %d arguments, limit 8", len(l.SignedInArgs))
	}
	for _, a := range l.SignedInArgs {
		if !safeResumeToken(a) {
			return errorf("signed_in_args %q: letters, digits and _ . / : = + - only", a)
		}
	}
	if l.SignedInMatch != "" {
		re, err := compileOnePattern(l.SignedInMatch)
		if err != nil {
			return errorf("signed_in_match: %w", err)
		}
		l.signedIn = re
	}
	return nil
}

// SignedIn reports whether output, what SignedInArgs printed, says the
// harness is signed in. ok is false when the manifest has no check.
func (l *Launch) SignedIn(output []byte) (signedIn, ok bool) {
	if l.signedIn == nil {
		return false, false
	}
	return l.signedIn.regexp().Match(output), true
}

// RiskyPermission reports whether mode turns approvals off.
func (l Launch) RiskyPermission(mode string) bool { return slices.Contains(l.RiskyPermissions, mode) }

const trustPathMark = `"{path}"`

func (l *Launch) checkTrustArgs() error {
	if len(l.TrustArgs) == 0 {
		if l.TrustFlagOnce {
			return errorf("trust_flag_once is set with no trust_args")
		}
		return nil
	}
	if len(l.TrustArgs) > 4 {
		return errorf("trust_args has %d arguments, limit 4", len(l.TrustArgs))
	}
	if f := l.TrustArgs[0]; len(f) < 2 || f[0] != '-' || !safeResumeToken(f) || strings.Contains(f, "=") {
		return errorf("trust_args %q: the first argument is a flag", f)
	}
	all := strings.Join(l.TrustArgs, "\n")
	if strings.Count(all, trustPathMark) != 1 || strings.Count(all, "{path}") != 1 {
		return errorf("trust_args: one argument holds %s, once", trustPathMark)
	}
	return nil
}

// TrustFolder returns the arguments that start the harness with path trusted
// for that launch. argv is the rest of the command line. ok is false when the
// manifest has no such arguments, when argv already passes a flag the harness
// reads one time, or when path cannot be written in them: it is not absolute,
// not UTF-8, or holds a control character.
func (l *Launch) TrustFolder(path string, argv []string) (args []string, ok bool) {
	if len(l.TrustArgs) == 0 || !filepath.IsAbs(path) || !utf8.ValidString(path) || strings.ContainsFunc(path, unicode.IsControl) {
		return nil, false
	}
	if l.TrustFlagOnce && slices.ContainsFunc(argv, func(a string) bool {
		return a == l.TrustArgs[0] || strings.HasPrefix(a, l.TrustArgs[0]+"=")
	}) {
		return nil, false
	}
	quoted := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
	args = make([]string, len(l.TrustArgs))
	for i, a := range l.TrustArgs {
		args[i] = strings.Replace(a, trustPathMark, quoted, 1)
	}
	return args, true
}
