package childproc

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

type personKey struct{}

// AsPerson returns ctx marked so that Git runs with the repository's own
// configuration, hooks included. Use it only for a git the person asked for
// themselves, never for one a pane can start.
func AsPerson(ctx context.Context) context.Context {
	return context.WithValue(ctx, personKey{}, true)
}

const gitWaitDelay = 2 * time.Second

func isPerson(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(personKey{}).(bool)
	return v
}

// Git returns git with args, to run in dir, with the settings above. ctx may
// be nil for a git with no deadline. The caller may add to cmd.Env, but must
// not replace it, and must not add a variable that points git at another
// repository: GitAt takes those. When the repository's config cannot be
// read, the command fails to start with that error, and git does not run.
func Git(ctx context.Context, dir string, args ...string) *exec.Cmd {
	return GitAt(ctx, dir, nil, args...)
}

// GitAt is Git for a repository that repoEnv names, such as the GIT_DIR and
// GIT_WORK_TREE of a jj workspace with no .git of its own. The overrides are
// read with repoEnv set, from the repository git will use.
//
// The overrides give every program key and every config hook
// (hook.<name>.command) the repository's config sets a value that runs
// nothing. They read every file the repository's own config includes,
// whatever the include's condition, because git worktree add checks the new
// worktree out with a child git where includeIf "gitdir:" or "onbranch:" can
// hold. An include path is joined as text and never cleaned, and git itself
// expands a leading ~ or %(prefix)/, so the walk opens the file git opens. An
// include that exists but cannot be read fails the command. hook.<event>.enabled=false turns off, on Git 2.55 and later, the
// hooks of configs no override reads: a submodule's or a local remote's.
// status and diff get --ignore-submodules=dirty, which beats a
// submodule.<name>.ignore=none in .gitmodules, diff, log and show get
// --submodule=short, so diff.submodule=diff starts no git in a submodule, and
// fetch and push get
// --no-recurse-submodules, so git never runs inside a submodule with that
// submodule's own config.
func GitAt(ctx context.Context, dir string, repoEnv []string, args ...string) *exec.Cmd {
	return gitCmd(ctx, dir, repoEnv, nil, args...)
}

// GitWith is Git for a git that starts another git in each of others with
// that folder's own config, such as git worktree remove, which runs git
// status in the worktree it removes. The overrides are read in dir and in
// each of others, so a config.worktree there is read too.
func GitWith(ctx context.Context, dir string, others []string, args ...string) *exec.Cmd {
	return gitCmd(ctx, dir, nil, others, args...)
}

func gitCmd(ctx context.Context, dir string, repoEnv, others []string, args ...string) *exec.Cmd {
	person := isPerson(ctx)
	if !person {
		args = diffFlags(args)
	}
	var cmd *exec.Cmd
	if ctx == nil {
		cmd = exec.Command("git", args...) //tuios:allow-exec the one place that builds git
	} else {
		cmd = exec.CommandContext(ctx, "git", args...) //tuios:allow-exec the one place that builds git
		ownGroup(cmd)
		cmd.WaitDelay = gitWaitDelay
	}
	Hide(cmd)
	cmd.Dir = dir
	env, err := gitEnv(ctx, dir, nil, repoEnv, others...)
	cmd.Env = env
	if err != nil {
		cmd.Err = err
	}
	return cmd
}

// GitEnv is env (os.Environ when nil) with the settings above for a git that
// runs in dir, for a program tuios starts that runs git itself, such as gh.
// It drops the variables that would point git at another repository or
// index, and sets git to never prompt, open an editor or take an optional
// lock on the index.
func GitEnv(ctx context.Context, dir string, env []string) ([]string, error) {
	return gitEnv(ctx, dir, env, nil)
}

func gitEnv(ctx context.Context, dir string, env, repoEnv []string, others ...string) ([]string, error) {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+len(repoEnv)+2*len(hookEvents)+40)
	n := 0
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if repoVar(name) {
			continue
		}
		if name == "GIT_CONFIG_COUNT" {
			if c, err := strconv.Atoi(value); err == nil && c > 0 {
				n = c
			}
		}
		out = append(out, kv)
	}
	out = append(out, "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true", "GIT_OPTIONAL_LOCKS=0")
	base := slices.Clip(out)
	out = append(out, repoEnv...)
	if isPerson(ctx) {
		return appendConfig(out, n, [][2]string{{"core.fsmonitor", "false"}}), nil
	}
	entries, err := repoEntries(ctx, dir, out)
	if err != nil {
		return out, err
	}
	for _, other := range others {
		more, err := repoEntries(ctx, other, base)
		if err != nil {
			return out, err
		}
		entries = append(entries, more...)
	}
	return appendConfig(out, n, append(overridesFrom(entries), fixedSettings()...)), nil
}

func repoVar(name string) bool {
	switch name {
	case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_NAMESPACE", "GIT_PREFIX", "GIT_IMPLICIT_WORK_TREE",
		"GIT_INTERNAL_SUPER_PREFIX", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE",
		"GIT_REPLACE_REF_BASE", "GIT_QUARANTINE_PATH", "GIT_CONFIG":
		return true
	}
	return false
}

var hookEvents = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit",
	"pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push", "pre-receive",
	"update", "proc-receive", "post-receive", "post-update",
	"reference-transaction", "push-to-checkout", "pre-auto-gc",
	"post-rewrite", "sendemail-validate", "fsmonitor-watchman",
	"p4-changelist", "p4-prepare-changelist", "p4-post-changelist",
	"p4-pre-submit", "post-index-change",
}

func fixedSettings() [][2]string {
	out := [][2]string{
		{"core.fsmonitor", "false"},
		{"core.hooksPath", os.DevNull},
		{"diff.external", ""},
		{"protocol.ext.allow", "never"},
		{"diff.ignoreSubmodules", "dirty"},
		{"diff.submodule", "short"},
		{"submodule.recurse", "false"},
		{"fetch.recurseSubmodules", "false"},
		{"push.recurseSubmodules", "no"},
	}
	for _, e := range hookEvents {
		out = append(out, [2]string{"hook." + e + ".enabled", "false"})
	}
	return out
}

func appendConfig(env []string, n int, kvs [][2]string) []string {
	env = sortx.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "GIT_CONFIG_COUNT=") })
	for i, kv := range kvs {
		idx := strconv.Itoa(n + i)
		env = append(env, "GIT_CONFIG_KEY_"+idx+"="+kv[0], "GIT_CONFIG_VALUE_"+idx+"="+kv[1])
	}
	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(n+len(kvs)))
}

type configEntry struct {
	key, value string
	trusted    bool
	origin     string
}

const maxIncludeDepth = 10

func repoOverrides(ctx context.Context, dir string, env []string) ([][2]string, error) {
	entries, err := repoEntries(ctx, dir, env)
	if err != nil {
		return nil, err
	}
	return overridesFrom(entries), nil
}

func repoEntries(ctx context.Context, dir string, env []string) ([]configEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := gitConfig(ctx, dir, env, "--show-scope", "--show-origin", "-z", "--list")
	if err != nil {
		return nil, err
	}
	entries := parseConfig(out, true)
	more, err := includedEntries(ctx, dir, env, entries)
	if err != nil {
		return nil, err
	}
	return append(entries, more...), nil
}

func gitConfig(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"config"}, args...)...) //tuios:allow-exec the config read Git is built from
	Hide(cmd)
	ownGroup(cmd)
	cmd.WaitDelay = time.Second
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := Run(cmd); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errfmt.Errorf("git config: %s", msg)
	}
	return stdout.Bytes(), nil
}

func parseConfig(out []byte, scoped bool) []configEntry {
	fields := strings.Split(string(out), "\x00")
	var entries []configEntry
	if !scoped {
		for _, f := range fields {
			if f == "" {
				continue
			}
			key, value, _ := strings.Cut(f, "\n")
			entries = append(entries, configEntry{key: key, value: value})
		}
		return entries
	}
	for i := 0; i+2 < len(fields); i += 3 {
		key, value, _ := strings.Cut(fields[i+2], "\n")
		origin, _ := strings.CutPrefix(fields[i+1], "file:")
		if !strings.HasPrefix(fields[i+1], "file:") {
			origin = ""
		}
		entries = append(entries, configEntry{key: key, value: value, trusted: trustedScope(fields[i]), origin: origin})
	}
	return entries
}

func includedEntries(ctx context.Context, dir string, env []string, entries []configEntry) ([]configEntry, error) {
	type pending struct {
		path  string
		depth int
	}
	var queue []pending
	add := func(from []configEntry, base string, depth int) error {
		for _, e := range from {
			if e.trusted || !includeKey(e.key) || e.value == "" {
				continue
			}
			p := e.value
			fileBase := base
			if e.origin != "" {
				fileBase = textDir(e.origin)
				if !filepath.IsAbs(fileBase) {
					fileBase = textJoin(dir, fileBase)
				}
			}
			if strings.HasPrefix(p, "~") || strings.HasPrefix(p, "%(prefix)/") {
				out, err := gitConfig(ctx, dir, env, "--file", os.DevNull, "--type=path", "--default", p, "--get", "tuios.include")
				if err != nil {
					return errfmt.Errorf("include %s: %w", p, err)
				}
				p = strings.TrimSuffix(string(out), "\n")
			}
			if !filepath.IsAbs(p) {
				p = textJoin(fileBase, p)
			}
			queue = append(queue, pending{p, depth})
		}
		return nil
	}
	if err := add(entries, dir, 1); err != nil {
		return nil, err
	}
	var out []configEntry
	seen := map[string]bool{}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if seen[next.path] || next.depth > maxIncludeDepth {
			continue
		}
		seen[next.path] = true
		if _, err := os.Stat(next.path); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		data, err := gitConfig(ctx, dir, env, "--file", next.path, "--no-includes", "-z", "--list")
		if err != nil {
			return nil, errfmt.Errorf("include %s: %w", next.path, err)
		}
		found := parseConfig(data, false)
		out = append(out, found...)
		if err := add(found, textDir(next.path), next.depth+1); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func textDir(path string) string {
	i := strings.LastIndexAny(path, "/"+string(filepath.Separator))
	if i < 0 {
		return "."
	}
	if i == 0 {
		return path[:1]
	}
	return path[:i]
}

func textJoin(dir, rel string) string {
	if strings.HasSuffix(dir, "/") || strings.HasSuffix(dir, string(filepath.Separator)) {
		return dir + rel
	}
	return dir + string(filepath.Separator) + rel
}

func includeKey(key string) bool {
	if key == "include.path" {
		return true
	}
	rest, ok := strings.CutPrefix(key, "includeif.")
	return ok && strings.HasSuffix(rest, ".path")
}

func configHookName(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, "hook.")
	if !ok {
		return "", false
	}
	i := strings.LastIndexByte(rest, '.')
	if i <= 0 {
		return "", false
	}
	switch rest[i+1:] {
	case "command", "event":
		return rest[:i], true
	}
	return "", false
}

func overridesFrom(entries []configEntry) [][2]string {
	var over [][2]string
	done := map[string]bool{}
	for _, e := range entries {
		if name, ok := configHookName(e.key); ok {
			key := "hook." + name + ".enabled"
			if !done[key] {
				done[key] = true
				over = append(over, [2]string{key, "false"})
			}
			continue
		}
		if e.trusted || done[e.key] {
			continue
		}
		neutral, multi, ok := programKey(e.key)
		if !ok {
			continue
		}
		done[e.key] = true
		var trusted []string
		for _, t := range entries {
			if t.trusted && t.key == e.key {
				trusted = append(trusted, t.value)
			}
		}
		switch {
		case multi:
			over = append(over, [2]string{e.key, ""})
			for _, v := range trusted {
				over = append(over, [2]string{e.key, v})
			}
		case len(trusted) > 0:
			over = append(over, [2]string{e.key, trusted[len(trusted)-1]})
		default:
			over = append(over, [2]string{e.key, neutral})
		}
	}
	return over
}

func trustedScope(scope string) bool {
	switch scope {
	case "system", "global", "command":
		return true
	}
	return false
}

func programKey(key string) (neutral string, multi, ok bool) {
	section, rest, found := strings.Cut(key, ".")
	if !found {
		return "", false, false
	}
	sub, name := "", rest
	if i := strings.LastIndexByte(rest, '.'); i >= 0 {
		sub, name = rest[:i], rest[i+1:]
	}
	switch section {
	case "filter":
		switch name {
		case "clean", "smudge", "process":
			return "", false, sub != ""
		case "required":
			return "false", false, sub != ""
		}
	case "diff":
		if sub == "" {
			return "", false, name == "external"
		}
		return "", false, name == "textconv" || name == "command"
	case "merge":
		return "", false, sub != "" && name == "driver"
	case "gpg":
		switch {
		case name == "program":
			switch sub {
			case "x509":
				return "gpgsm", false, true
			case "ssh":
				return "ssh-keygen", false, true
			}
			return "gpg", false, true
		case sub == "ssh" && name == "defaultkeycommand":
			return "", false, true
		}
	case "core":
		if sub != "" {
			return "", false, false
		}
		switch name {
		case "sshcommand":
			return "ssh", false, true
		case "askpass", "alternaterefscommand":
			return "", false, true
		case "gitproxy":
			return "none", false, true
		}
	case "remote":
		switch name {
		case "uploadpack":
			return "git-upload-pack", false, sub != ""
		case "receivepack":
			return "git-receive-pack", false, sub != ""
		}
	case "credential":
		return "", true, name == "helper"
	case "lfs":
		switch {
		case strings.HasPrefix(sub, "customtransfer.") && name == "path":
			return "", false, true
		case strings.HasPrefix(sub, "extension.") && (name == "clean" || name == "smudge"):
			return "", false, true
		}
	}
	return "", false, false
}

func diffFlags(args []string) []string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-c" || a == "-C":
			i++
			continue
		case strings.HasPrefix(a, "-"):
			continue
		}
		var extra []string
		switch a {
		case "diff":
			extra = []string{"--no-ext-diff", "--no-textconv", "--submodule=short", "--ignore-submodules=dirty"}
		case "log", "show":
			extra = []string{"--no-ext-diff", "--no-textconv", "--submodule=short"}
		case "status", "diff-files", "diff-index":
			extra = []string{"--ignore-submodules=dirty"}
		case "fetch", "pull", "push":
			extra = []string{"--no-recurse-submodules"}
		default:
			return args
		}
		out := make([]string, 0, len(args)+len(extra))
		out = append(out, args[:i+1]...)
		out = append(out, extra...)
		return append(out, args[i+1:]...)
	}
	return args
}

// PushArgs returns what a push from dir to remote needs before and after
// "push", so that a repository on this machine that the push reaches runs
// no program of its own. git starts git-receive-pack itself for a remote that
// is a path or a file:// URL, and clears the GIT_CONFIG_* variables Git sets
// before it does, so receive-pack would read that repository's hooks and
// config alone. For such a remote the push gets a --receive-pack that sets
// the overrides on its command line, read from that repository's config,
// and the push gets --no-signed. git picks the repository folder there, so a
// decoy folder cannot hide its config.
// For any other remote it gets protocol.file.allow=never, so a URL that
// changes to a local one after the check is refused. The person's own push
// gets neither.
func PushArgs(ctx context.Context, dir, remote string) (pre, post []string, err error) {
	if isPerson(ctx) {
		return nil, nil, nil
	}
	cmd := Git(ctx, dir, "remote", "get-url", "--push", "--all", "--", remote)
	out, err := cmd.Output()
	if err != nil {
		return nil, nil, errfmt.Errorf("git remote get-url %s: %w", remote, err)
	}
	var local []string
	for u := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if p, ok := localURL(strings.TrimSpace(u)); ok {
			if !filepath.IsAbs(p) {
				p = filepath.Join(dir, p)
			}
			local = append(local, p)
		}
	}
	if len(local) == 0 {
		return []string{"-c", "protocol.file.allow=never"}, nil, nil
	}
	env, err := gitEnv(ctx, dir, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	var settings [][2]string
	for _, p := range local {
		gitDir, ok := receiveDir(ctx, p, env)
		if !ok {
			return nil, nil, errfmt.Errorf("push to %s: not a git repository", p)
		}
		over, err := repoOverrides(ctx, gitDir, append(slices.Clip(env), "GIT_DIR="+gitDir))
		if err != nil {
			return nil, nil, err
		}
		settings = append(settings, over...)
	}
	settings = append(settings, fixedSettings()...)
	settings = append(settings, [2]string{"core.alternateRefsCommand", ""}, [2]string{"receive.denyCurrentBranch", "refuse"}, [2]string{"receive.autogc", "false"})
	var b strings.Builder
	b.WriteString("git")
	for _, kv := range settings {
		b.WriteString(" -c ")
		b.WriteString(shellQuote(kv[0] + "=" + kv[1]))
	}
	b.WriteString(" receive-pack")
	return nil, []string{"--no-signed", "--receive-pack=" + b.String()}, nil
}

func localURL(url string) (string, bool) {
	if url == "" {
		return "", false
	}
	if p, ok := strings.CutPrefix(url, "file://"); ok {
		return filepath.FromSlash(p), true
	}
	if strings.Contains(url, "://") {
		return "", false
	}
	colon := strings.IndexByte(url, ':')
	slash := strings.IndexByte(url, '/')
	if colon < 0 || (slash >= 0 && slash < colon) {
		return url, true
	}
	if colon == 1 && len(url) > 2 && (url[2] == '/' || url[2] == '\\') {
		c := url[0] | 0x20
		return url, c >= 'a' && c <= 'z'
	}
	return "", false
}

func receiveDir(ctx context.Context, path string, env []string) (string, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, suffix := range []string{"/.git", "", ".git/.git", ".git"} {
		p := path + suffix
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, "git", "--git-dir="+p, "rev-parse", "--absolute-git-dir") //tuios:allow-exec asks git which folder is a git directory
		Hide(cmd)
		ownGroup(cmd)
		cmd.WaitDelay = time.Second
		cmd.Env = env
		out, err := cmd.Output()
		switch {
		case err == nil:
			return strings.TrimSpace(string(out)), true
		case !st.IsDir():
			return "", false
		}
	}
	return "", false
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
