package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const fakeTrustScript = `#!/bin/sh
me=${0##*/}
printf '%s\n' "$@" > "$TRUST_LOG/args.tmp"
mv "$TRUST_LOG/args.tmp" "$TRUST_LOG/args"
here=$(pwd -P)
for a in "$@"; do
  case $me:$a in
  codex:"projects={\"$here\"={trust_level=\"trusted\"}}") trusted=1;;
  agy:*"\"trustedWorkspaces\":[\"$here\"]"*) trusted=1;;
  esac
done
stty raw -echo
if [ -z "$trusted" ]; then
  : > "$TRUST_LOG/asked"
  case $me in
  codex) n=2; printf '\033[2J\033[H Trust this folder? Codex can read, edit, and run files here.\r\n\r\n \342\200\272 1. Trust and continue\r\n   2. Back to Agent Command Center\r\n\r\n enter continue \302\267 esc back\r\n';;
  agy) n=1; printf '\033[2J\033[HDo you trust the contents of this project?\r\n> Yes, I trust this folder\r\n  No, exit\r\n  Navigate enter Confirm\r\n';;
  claude) n=1; printf '\033]7501;state=blocked:kind=permission:app=claude-code\033\\'; printf '\033[2J\033[H Trust this repository?\r\n %s\r\n \342\235\257 No, exit\r\n   Yes, I trust this repository\r\n enter to confirm \302\267 esc to cancel\r\n' "$here";;
  esac
  if [ "$me" = claude ]; then
    down=$(dd bs=1 count=3 2>/dev/null)
    printf '%s' "$down" > "$TRUST_LOG/keys"
    [ "$down" = "$(printf '\033[B')" ] || exit 1
    printf '\033[2J\033[H Trust this repository?\r\n %s\r\n   No, exit\r\n \342\235\257 Yes, I trust this repository\r\n enter to confirm \302\267 esc to cancel\r\n' "$here"
  fi
  dd bs=1 count=$n 2>/dev/null >> "$TRUST_LOG/keys"
fi
printf '\033[2J\033[Hstarted\r\n'
exec sleep 60
`

type trustFixture struct {
	t    *testing.T
	d    *Daemon
	sp   string
	repo string
	bin  string
	n    int
}

func newTrustFixture(t *testing.T) *trustFixture {
	t.Helper()
	d, sp, repo := worktreeFixture(t)
	f := &trustFixture{t: t, d: d, sp: sp, bin: t.TempDir()}
	f.repo = realPath(repo)
	for _, name := range []string{"claude", "codex", "agy"} {
		if err := os.WriteFile(filepath.Join(f.bin, name), []byte(fakeTrustScript), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *trustFixture) git(args ...string) {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (f *trustFixture) worktree(name string) string {
	f.t.Helper()
	dir := filepath.Join(realPath(f.t.TempDir()), name)
	f.git("-C", f.repo, "worktree", "add", "-q", "-b", name, dir)
	return dir
}

func (f *trustFixture) call(params map[string]any) map[string]any {
	f.t.Helper()
	return callVerb(f.t, dialVerb(f.t, f.sp), "trusted-repos", params)
}

func writtenTo(t *testing.T, path string) string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if data, _ := os.ReadFile(path); len(data) > 0 {
			return string(data)
		}
	}
	t.Fatalf("nothing was written to %s", path)
	return ""
}

type trustStart struct {
	outcome, window, session string
	args, keys               string
	asked                    bool
}

func (s trustStart) waits(agent string) bool {
	return s.asked && s.keys == "" && (agent == "agy" || s.outcome == string(agentStartBlocked))
}

func (f *trustFixture) start(agent, dir string, trusted bool) trustStart {
	f.t.Helper()
	f.n++
	log := f.t.TempDir()
	wait := 10000 * testDeadlineScale
	if trusted || agent == "agy" {
		wait = 500
	}
	name := "trust-" + string(rune('a'+f.n))
	res := result(f.t, callVerb(f.t, dialVerb(f.t, f.sp), "start-agent", map[string]any{
		"session": name, "agent": agent, "cwd": dir, "ready_timeout": wait,
		"env": map[string]string{"PATH": f.bin + string(os.PathListSeparator) + os.Getenv("PATH"), "TRUST_LOG": log},
	}))
	got := trustStart{session: name}
	got.outcome, _ = res["outcome"].(string)
	got.window, _ = res["window_id"].(string)
	_, err := os.Stat(filepath.Join(log, "asked"))
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); !trusted && err != nil && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
		_, err = os.Stat(filepath.Join(log, "asked"))
	}
	args, _ := os.ReadFile(filepath.Join(log, "args"))
	keys, _ := os.ReadFile(filepath.Join(log, "keys"))
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); trusted && agent == "claude" && len(keys) < len("\x1b[B\r") && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
		keys, _ = os.ReadFile(filepath.Join(log, "keys"))
	}
	if trusted {
		_, err = os.Stat(filepath.Join(log, "asked"))
	}
	got.args, got.keys, got.asked = string(args), string(keys), err == nil
	return got
}

// TestAWorktreeOfATrustedRepositoryStartsTrusted: the person adds one
// repository, and a worktree of it starts in each harness with nothing for the
// person to answer. Codex and Antigravity get an argument and never ask. Claude
// Code has none, so its prompt is answered once. It reports that it waits
// before tuios knows which agent runs in the pane, as the real one does. A
// folder outside asks as before, and so does a clone.
//
// Negative control: with trustedHome always false, each worktree start ends as
// blocked. With it always true, the folder outside starts with no prompt. With
// the look counting its tries while the agent is unknown, claude reads nothing.
func TestAWorktreeOfATrustedRepositoryStartsTrusted(t *testing.T) {
	f := newTrustFixture(t)
	wt := f.worktree("feature")
	clone := filepath.Join(realPath(t.TempDir()), "clone")
	f.git("clone", "-q", f.repo, clone)
	outside := realPath(t.TempDir())

	if got := f.start("claude", wt, false); !got.waits("claude") {
		t.Fatalf("before the person trusts the repository: %+v, want the prompt", got)
	}
	res := result(t, f.call(map[string]any{"action": "add", "repo": wt}))
	if res["repo"] != f.repo {
		t.Fatalf("a worktree added %v, want its main checkout %s", res["repo"], f.repo)
	}
	for _, agent := range []string{"codex", "agy", "claude"} {
		for _, dir := range []string{wt, f.repo} {
			got := f.start(agent, dir, true)
			if got.outcome == string(agentStartBlocked) || got.asked != (agent == "claude") {
				t.Errorf("%s in %s: %+v, want no prompt left", agent, dir, got)
			}
			if agent == "claude" && got.keys != "\x1b[B\r" {
				t.Errorf("claude read %q, want down and enter", got.keys)
			}
			eventually(t, agent+": the use is on record", 5*time.Second, func() bool {
				log := jsonParams(result(t, callVerb(t, dialVerb(t, f.sp), "agent-activity", map[string]any{"session": got.session, "window": got.window})))
				return strings.Contains(log, `"trust"`) && strings.Contains(log, f.repo)
			})
		}
		for what, dir := range map[string]string{"a folder outside": outside, "a clone": clone} {
			if agent == "codex" && dir == clone {
				continue
			}
			if got := f.start(agent, dir, false); !got.waits(agent) || strings.Contains(got.args, dir) {
				t.Errorf("%s in %s: %+v, want its prompt", agent, what, got)
			}
		}
	}

	log := t.TempDir()
	t.Setenv("TRUST_LOG", log)
	res = result(t, callVerb(t, dialVerb(t, f.sp), "new-worktree", map[string]any{"repo": f.repo, "branch": "made", "command": []string{filepath.Join(f.bin, "codex")}}))
	made, _ := res["path"].(string)
	args := writtenTo(t, filepath.Join(log, "args"))
	if !strings.Contains(args, realPath(made)) {
		t.Errorf("new-worktree in %s started codex with %q, want the folder trusted", made, args)
	}

	result(t, f.call(map[string]any{"action": "remove", "repo": f.repo}))
	if got := f.start("codex", wt, false); !got.waits("codex") {
		t.Errorf("after the person removed the repository: %+v, want the prompt", got)
	}
}

// TestOnlyThePersonTrustsARepository: a pane with every grant and a process
// that the daemon started, as a hook and a plugin are, can neither change the
// list nor read it. A link changes nothing, also when the person is behind it.
//
// Negative control: with the callerIsPerson check removed from
// verbTrustedRepos, the pane adds the repository.
func TestOnlyThePersonTrustsARepository(t *testing.T) {
	f := newTrustFixture(t)
	sess, a, _ := twoWindowSession(t, f.d, "crew")
	all := GrantAdmin | GrantRespond
	f.d.manager.grants.set(a, &all)
	calls := []map[string]any{
		{"action": "add", "repo": f.repo},
		{"action": "add", "session": sess.Name(), "window": a},
		{"action": "remove", "repo": f.repo},
		{},
	}
	var asHook []map[string]any
	for _, p := range calls {
		asHook = append(asHook, map[string]any{"verb": "trusted-repos", "params": p})
	}
	for i, resp := range callAsChildProcess(t, f.sp, "pane", asHook...) {
		if got := errCode(t, resp); got != ErrVerbForbidden {
			t.Errorf("a process the daemon started, with %v, answered %q, want forbidden", calls[i], got)
		}
	}
	f.d.setApprovalPeer(func(*connState) (bool, string) { return true, a })
	for _, p := range calls {
		if got := errCode(t, f.call(p)); got != ErrVerbForbidden {
			t.Errorf("a pane with %v answered %q, want forbidden", p, got)
		}
	}
	for _, human := range []bool{false, true} {
		link := &connState{viaLink: true, linkHuman: human}
		if _, verr := f.d.verbTrustedRepos(link, []byte(`{"action":"add","repo":"`+f.repo+`"}`)); verr == nil || verr.Code != ErrVerbForbidden {
			t.Errorf("a link (person %v) that adds: %v, want forbidden", human, verr)
		}
	}
	if repos, _ := f.d.trustedRepos.list(); len(repos) != 0 {
		t.Fatalf("the list holds %v", repos)
	}
}

// TestAFolderOthersCanWriteIsNotTrusted: trust stops when another user can
// change the folder, the repository or a folder above it.
func TestAFolderOthersCanWriteIsNotTrusted(t *testing.T) {
	f := newTrustFixture(t)
	wt := f.worktree("open")
	result(t, f.call(map[string]any{"action": "add", "repo": f.repo}))
	covered := func(dir string) bool { _, ok := f.d.trustedHome(dir); return ok }
	if !covered(wt) {
		t.Fatal("the worktree is not covered")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(wt, link); err != nil {
		t.Fatal(err)
	}
	if !covered(link) {
		t.Error("a symlink to the worktree is not covered")
	}
	for _, dir := range []string{wt, filepath.Dir(wt), f.repo, filepath.Join(f.repo, ".git")} {
		st, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		if covered(wt) {
			t.Errorf("the worktree is covered while others can write in %s", dir)
		}
		if err := os.Chmod(dir, st.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
	if !covered(wt) {
		t.Fatal("the worktree is not covered after the modes were put back")
	}
}

// TestTheInboxOffersTheRepositoryOfATrustPrompt: the item names the prompt and
// the repository, and taking the offer adds the repository and answers the
// prompt. A window that no longer runs in the repository the person saw adds
// nothing.
func TestTheInboxOffersTheRepositoryOfATrustPrompt(t *testing.T) {
	f := newTrustFixture(t)
	wt := f.worktree("offer")
	got := f.start("claude", wt, false)
	var offer *TrustOffer
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); offer == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the item has no offer")
		}
		items, _, _ := f.d.attention.list(attentionQuery{})
		for _, it := range items {
			if it.Window == got.window {
				offer = it.TrustOffer
			}
		}
	}
	if offer.Repo != f.repo || offer.Name != filepath.Base(f.repo) || offer.PromptID == "" {
		t.Fatalf("the offer is %+v", offer)
	}
	if code := errCode(t, f.call(map[string]any{"action": "add", "window": got.window, "repo": wt})); code != ErrVerbInvalidParams {
		t.Errorf("a window outside the repository named answered %q", code)
	}
	res := result(t, f.call(map[string]any{"action": "add", "window": got.window, "repo": offer.Repo}))
	if res["answered"] != true {
		t.Errorf("the prompt was not answered: %v", res)
	}
	repos, _ := f.d.trustedRepos.list()
	if !slices.ContainsFunc(repos, func(r TrustedRepo) bool { return r.Path == f.repo }) || len(repos) != 1 {
		t.Errorf("the list holds %v", repos)
	}
}
