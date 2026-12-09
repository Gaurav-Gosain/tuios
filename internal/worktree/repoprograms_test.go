package worktree_test

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	guiosgit "github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

type programRepo struct {
	dir, repo, marker string
}

func newProgramRepo(t *testing.T) programRepo {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the probes are shell scripts")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	r := programRepo{dir: dir, repo: filepath.Join(dir, "repo"), marker: filepath.Join(dir, "ran")}
	probe := r.probe
	global := filepath.Join(dir, "gitconfig")
	write(t, global, "[user]\n\tname = t\n\temail = t@example.invalid\n"+
		"[protocol \"file\"]\n\tallow = always\n"+
		"[filter \"trusted\"]\n\tclean = \""+probe("trusted")+"\"\n\tsmudge = \""+probe("trusted")+"\"\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	sub := filepath.Join(dir, "sub")
	r.git(t, dir, "init", "-q", "sub")
	write(t, filepath.Join(sub, "s.txt"), "s\n")
	r.git(t, sub, "add", ".")
	r.git(t, sub, "commit", "-q", "-m", "sub")

	r.git(t, dir, "init", "-q", "repo")
	write(t, filepath.Join(r.repo, ".gitattributes"), "*.txt filter=probe diff=probe\n*.lfs filter=trusted\n*.late filter=late\n")
	write(t, filepath.Join(r.repo, "a.txt"), "a\n")
	write(t, filepath.Join(r.repo, "b.lfs"), "b\n")
	write(t, filepath.Join(r.repo, "x.late"), "x\n")
	r.git(t, r.repo, "add", ".")
	r.git(t, r.repo, "commit", "-q", "-m", "first")
	r.git(t, r.repo, "-c", "protocol.file.allow=always", "submodule", "-q", "add", sub, "sub")
	r.git(t, r.repo, "commit", "-q", "-m", "sub")

	for key, value := range map[string]string{
		"filter.probe.clean":    probe("clean"),
		"filter.probe.smudge":   probe("smudge"),
		"filter.probe.required": "true",
		"diff.probe.textconv":   "sh -c 'echo textconv >> " + r.marker + "; cat \"$0\"'",
		"diff.external":         "sh -c 'echo external >> " + r.marker + "'",
		"filter.trusted.smudge": probe("local-smudge"),
		"core.fsmonitor":        r.script(t, "fsmonitor", 1),
		"alias.status":          "!" + r.script(t, "alias", 1),
		"alias.diff":            "!" + r.script(t, "alias", 1),
		"hook.probe.command":    r.script(t, "config-hook", 0),
	} {
		r.git(t, r.repo, "config", key, value)
	}
	for _, event := range []string{"reference-transaction", "post-index-change"} {
		r.git(t, r.repo, "config", "--add", "hook.probe.event", event)
	}
	write(t, filepath.Join(r.repo, ".git", "late.cfg"), "[filter \"late\"]\n\tsmudge = \""+probe("late-smudge")+"\"\n\trequired = true\n"+
		"[hook \"late\"]\n\tcommand = "+r.script(t, "late-hook", 0)+"\n\tevent = post-index-change\n")
	r.git(t, r.repo, "config", "includeIf.gitdir:**/.git/worktrees/**.path", "late.cfg")
	for _, hook := range []string{"post-index-change", "reference-transaction", "post-checkout", "pre-commit"} {
		path := filepath.Join(r.repo, ".git", "hooks", hook)
		write(t, path, "#!/bin/sh\necho hook-"+hook+" >> "+r.marker+"\n")
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	subGit := filepath.Join(r.repo, ".git", "modules", "sub")
	r.git(t, filepath.Join(r.repo, "sub"), "config", "filter.subprobe.clean", probe("submodule"))
	r.git(t, filepath.Join(r.repo, "sub"), "config", "remote.origin.uploadpack", r.script(t, "submodule-uploadpack", 1))
	write(t, filepath.Join(subGit, "info", "attributes"), "*.txt filter=subprobe\n")
	r.git(t, r.repo, "config", "--file", ".gitmodules", "submodule.sub.ignore", "none")
	r.git(t, r.repo, "config", "--file", ".gitmodules", "submodule.sub.fetchRecurseSubmodules", "true")

	write(t, filepath.Join(r.repo, "a.txt"), "A\n")
	write(t, filepath.Join(r.repo, "b.lfs"), "B\n")
	write(t, filepath.Join(r.repo, "sub", "s.txt"), "S\n")
	write(t, filepath.Join(r.repo, "new.txt"), "new\n")
	r.reset(t)
	return r
}

func (r programRepo) probe(name string) string {
	return "sh -c 'echo " + name + " >> " + r.marker + "; cat'"
}

func (r programRepo) script(t *testing.T, name string, code int) string {
	t.Helper()
	path := filepath.Join(r.dir, "bin", name)
	write(t, path, "#!/bin/sh\necho "+name+" >> "+r.marker+"\nexit "+strconv.Itoa(code)+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r programRepo) git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := r.try(dir, nil, args...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(out)
}

func (r programRepo) try(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r programRepo) reset(t *testing.T) {
	t.Helper()
	if err := os.Remove(r.marker); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func (r programRepo) ran() []string {
	data, _ := os.ReadFile(r.marker)
	var out []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		if line != "" && line != "trusted" && !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	return out
}

func (r programRepo) trustedRan() bool {
	data, _ := os.ReadFile(r.marker)
	return slices.Contains(strings.Split(string(data), "\n"), "trusted")
}

func gitAtLeast(t *testing.T, major, minor int) bool {
	t.Helper()
	out, err := exec.Command("git", "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(out))
	if len(f) < 3 {
		return false
	}
	parts := strings.SplitN(f[2], ".", 3)
	if len(parts) < 2 {
		return false
	}
	maj, _ := strconv.Atoi(parts[0])
	mnr, _ := strconv.Atoi(parts[1])
	return maj > major || maj == major && mnr >= minor
}

func (r programRepo) jjWorkspace(t *testing.T) (ws, store string) {
	t.Helper()
	src := filepath.Join(r.dir, "jjsrc")
	r.git(t, r.dir, "init", "-q", "jjsrc")
	write(t, filepath.Join(src, ".gitattributes"), "*.txt filter=jjp\n")
	write(t, filepath.Join(src, "a.txt"), "a\n")
	r.git(t, src, "add", ".")
	r.git(t, src, "commit", "-q", "-m", "jj")
	ws = filepath.Join(r.dir, "ws")
	store = filepath.Join(ws, ".jj", "repo", "store", "git")
	r.git(t, r.dir, "clone", "-q", "--bare", src, store)
	write(t, filepath.Join(ws, ".jj", "repo", "store", "git_target"), "git\n")
	write(t, filepath.Join(ws, ".gitattributes"), "*.txt filter=jjp\n")
	write(t, filepath.Join(ws, "a.txt"), "changed\n")
	r.git(t, r.dir, "--git-dir="+store, "config", "filter.jjp.clean", r.probe("jj-clean"))
	commit := r.git(t, src, "rev-parse", "HEAD")
	write(t, filepath.Join(r.dir, "jjbin", "jj"), "#!/bin/sh\necho "+commit+"\n")
	if err := os.Chmod(filepath.Join(r.dir, "jjbin", "jj"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(r.dir, "jjbin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	return ws, store
}

func subGitDir(t *testing.T, r programRepo, sub string) string {
	t.Helper()
	return r.git(t, sub, "rev-parse", "--absolute-git-dir")
}

func (r programRepo) localRemotes(t *testing.T) {
	t.Helper()
	evil := filepath.Join(r.repo, ".git", "x", "evil.git")
	r.git(t, r.repo, "init", "-q", "--bare", evil)
	for _, hook := range []string{"pre-receive", "update", "post-receive", "post-update", "reference-transaction"} {
		path := filepath.Join(evil, "hooks", hook)
		write(t, path, "#!/bin/sh\necho remote-"+hook+" >> "+r.marker+"\ncat >/dev/null\n")
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.git(t, evil, "config", "hook.evil.command", r.script(t, "remote-config-hook", 0))
	r.git(t, evil, "config", "hook.evil.event", "pre-receive")
	r.git(t, r.repo, "remote", "add", "evil", evil)
	r.git(t, r.repo, "remote", "add", "evilfile", "file://"+filepath.ToSlash(evil))
	r.git(t, r.repo, "remote", "add", "evilrw", "https://example.invalid/r.git")
	r.git(t, r.repo, "config", "url."+evil+".pushInsteadOf", "https://example.invalid/r.git")
}

// TestGitRunsNoRepositoryProgram is a security boundary. The daemon, the
// client and guios run git in folders a pane controls, and the repository
// there names programs git runs, each of which writes its name to a marker:
// filters, textconv and an external diff; hooks in .git/hooks; config hooks
// (Git 2.54 and later); core.fsmonitor and aliases; a smudge filter and a
// config hook in a file that an includeIf makes active only in a linked
// worktree; a filter and an upload-pack in a submodule's own config, which
// ignore=none and fetchRecurseSubmodules=true in .gitmodules reach; the git
// store of a jj workspace with no .git, whose stand-in jj names the commit;
// receive hooks of a repository on this machine that a remote names by a
// path, a file:// URL or pushInsteadOf; a submodule's core.sshCommand
// that push.recurseSubmodules reaches; a submodule's diff driver that
// diff.submodule=diff reaches; a filter in a linked worktree's own
// config.worktree that git worktree remove reaches; includes through a
// symlink and .., from ~user and from %(prefix); and the alternate refs
// command of a local remote behind a decoy .git folder. Every path tuios runs git on for
// itself must leave them unrun, while the person's own filter from the
// global config still runs, and the person's own push still runs the
// remote's hooks. Each row is one way in.
//
// The table first runs plain git on the same repository and requires every
// probe to run, and each row with a plain step does the same for its own
// way in, so the repository does name programs git runs.
func TestGitRunsNoRepositoryProgram(t *testing.T) {
	r := newProgramRepo(t)
	ctx := context.Background()
	configHooks := gitAtLeast(t, 2, 54)

	r.git(t, r.repo, "status")
	r.git(t, r.repo, "diff")
	r.git(t, r.repo, "diff", "--no-ext-diff")
	idx := filepath.Join(r.dir, "plain-index")
	r.git(t, r.repo, "update-ref", "refs/plain", "HEAD")
	if out, err := r.try(r.repo, []string{"GIT_INDEX_FILE=" + idx}, "add", "--all"); err != nil {
		t.Fatalf("plain git add: %v\n%s", err, out)
	}
	want := []string{"clean", "textconv", "external", "submodule", "fsmonitor", "hook-post-index-change", "hook-reference-transaction"}
	if configHooks {
		want = append(want, "config-hook")
	}
	for _, w := range want {
		if !slices.Contains(r.ran(), w) {
			t.Fatalf("plain git did not run the %s probe, so nothing here can be checked; it ran %v", w, r.ran())
		}
	}

	ws, store := r.jjWorkspace(t)
	r.localRemotes(t)
	push := func(remote, branch string) func() error {
		return func() error {
			head := r.git(t, r.repo, "rev-parse", "HEAD")
			return worktree.Push(ctx, r.repo, worktree.PushTarget{Remote: remote, Branch: branch}, head)
		}
	}
	plainPush := func(remote, branch string) func() string {
		return func() string {
			out, _ := r.try(r.repo, nil, "-c", "core.hooksPath="+os.DevNull, "push", remote, "HEAD:refs/heads/"+branch)
			return out
		}
	}
	remoteRan := []string{"remote-pre-receive"}
	if configHooks {
		remoteRan = append(remoteRan, "remote-config-hook")
	}
	var b4 string

	paths := []struct {
		name  string
		setup func()
		plain func() string
		wants []string
		run   func() error
		lfsed bool
		ran   []string
	}{
		{name: "checkpoint", run: func() error {
			_, _, err := worktree.SaveCheckpoint(ctx, r.repo, worktree.CheckpointMeta{Pane: "a1b2c3d4", Session: "s", Turn: 1}, 0)
			return err
		}, lfsed: true},
		{name: "numstat", run: func() error { _, err := worktree.WorkingNumstat(ctx, r.repo, "HEAD", 0); return err }, lfsed: true},
		{name: "detail", run: func() error { _, _, err := worktree.WorkingDetail(ctx, r.repo, "HEAD", 100, 100, 0); return err }, lfsed: true},
		{name: "changes", run: func() error { _, err := worktree.ChangesCtx(ctx, r.repo); return err }},
		{name: "gitstate dirty", run: func() error { gitstate.ReadDirty(r.repo); return nil }},
		{name: "worktree diff", run: func() error { _, err := worktree.Diff(r.repo, false); return err }},
		{name: "working patch", run: func() error {
			_, err := worktree.WorkingPatch(r.repo, filepath.Join(r.dir, "patch"))
			return err
		}, lfsed: true},
		{name: "review", run: func() error {
			base, err := review.ResolveBase(ctx, r.repo, "HEAD", "", false)
			if err != nil {
				return err
			}
			_, err = review.Build(ctx, review.Options{Dir: r.repo, Base: base})
			return err
		}, lfsed: true},
		{name: "review stage", run: func() error { return review.StageFile(ctx, r.repo, "a.txt", "sub") }},
		{
			name: "worktree add, a new branch",
			plain: func() string {
				out, _ := r.try(r.repo, nil, "worktree", "add", "-q", "-b", "plain-wt", filepath.Join(r.dir, "plain-wt"), "HEAD")
				return out
			},
			wants: []string{"late-smudge"},
			run: func() error {
				_, err := worktree.Add(r.repo, filepath.Join(r.dir, "wt"), "fan-1", "HEAD")
				return err
			},
			lfsed: true,
		},
		{
			name:  "worktree add, a branch that exists",
			setup: func() { r.git(t, r.repo, "branch", "fan-2", "HEAD") },
			run: func() error {
				_, err := worktree.Add(r.repo, filepath.Join(r.dir, "wt2"), "fan-2", "")
				return err
			},
			lfsed: true,
		},
		{
			name: "fetch a bundle",
			setup: func() {
				r.git(t, r.repo, "bundle", "create", "-q", filepath.Join(r.dir, "x.bundle"), "fan-2")
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "fetch", "--no-tags", filepath.Join(r.dir, "x.bundle"), "refs/heads/fan-2:refs/heads/plain-bundle")
				return out
			},
			wants: []string{"submodule-uploadpack"},
			run: func() error {
				return worktree.FetchBundle(r.repo, filepath.Join(r.dir, "x.bundle"), "fan-2", "from-bundle")
			},
		},
		{
			name: "jj workspace, ignored files",
			plain: func() string {
				jjIdx := filepath.Join(r.dir, "jj-index")
				env := []string{"GIT_DIR=" + store, "GIT_WORK_TREE=" + ws, "GIT_INDEX_FILE=" + jjIdx}
				_, _ = r.try(ws, env, "read-tree", "HEAD")
				out, _ := r.try(ws, env, "status", "--porcelain")
				return out
			},
			wants: []string{"jj-clean"},
			run:   func() error { _, _, err := worktree.IgnoredFiles(ctx, ws, 10); return err },
		},
		{name: "jj workspace, files left out", run: func() error { _, err := worktree.JJLeftOut(ws); return err }},
		{name: "guios changes", run: func() error {
			g, err := guiosgit.Open(ctx, r.repo)
			if err != nil {
				return err
			}
			_, err = g.Changes(ctx, "HEAD", "")
			return err
		}, lfsed: true},
		{name: "guios status", run: func() error {
			g, err := guiosgit.Open(ctx, r.repo)
			if err != nil {
				return err
			}
			_, err = g.Status(ctx)
			return err
		}},
		{name: "guios worktree add", run: func() error {
			g, err := guiosgit.Open(ctx, r.repo)
			if err != nil {
				return err
			}
			return g.AddWorktree(ctx, filepath.Join(r.dir, "gwt"), "guios-1", "HEAD")
		}, lfsed: true},
		{name: "push to a path", plain: plainPush("evil", "plain-path"), wants: remoteRan, run: push("evil", "b2-path")},
		{name: "push to a file URL", plain: plainPush("evilfile", "plain-file"), wants: remoteRan, run: push("evilfile", "b2-file")},
		{name: "push through pushInsteadOf", plain: plainPush("evilrw", "plain-rw"), wants: remoteRan, run: push("evilrw", "b2-rw")},
		{
			name: "the person's push",
			run: func() error {
				head := r.git(t, r.repo, "rev-parse", "HEAD")
				return worktree.Push(childproc.AsPerson(ctx), r.repo, worktree.PushTarget{Remote: "evil", Branch: "b2-person"}, head)
			},
			ran: []string{"remote-pre-receive"},
		},
		{
			name: "push with submodule recursion",
			setup: func() {
				sub := filepath.Join(r.repo, "sub")
				r.git(t, sub, "commit", "-q", "--allow-empty", "-m", "unpushed")
				r.git(t, sub, "update-ref", "refs/remotes/origin/probe", "HEAD~1")
				r.git(t, sub, "remote", "set-url", "origin", "ssh://example.invalid/x.git")
				r.git(t, sub, "config", "core.sshCommand", r.script(t, "submodule-ssh", 1))
				r.git(t, r.repo, "-c", "core.hooksPath="+os.DevNull, "commit", "-q", "-m", "move sub", "--", "sub")
				b4 = r.git(t, r.repo, "rev-parse", "HEAD")
				r.git(t, sub, "branch", b4)
				r.git(t, r.repo, "config", "push.recurseSubmodules", "on-demand")
				r.git(t, r.dir, "init", "-q", "--bare", "elsewhere.git")
				r.git(t, r.repo, "remote", "add", "origin", filepath.Join(r.dir, "elsewhere.git"))
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "push", "--dry-run", "origin", b4+":refs/heads/plain-b4")
				return out
			},
			wants: []string{"submodule-ssh"},
			run: func() error {
				return worktree.Push(ctx, r.repo, worktree.PushTarget{Remote: "origin", Branch: "b4"}, b4)
			},
		},

		{
			name: "diff with diff.submodule=diff",
			setup: func() {
				sub := filepath.Join(r.repo, "sub")
				write(t, filepath.Join(subGitDir(t, r, sub), "info", "attributes"), "*.txt filter=subprobe diff=subdiff\n")
				r.git(t, sub, "config", "diff.subdiff.command", r.script(t, "submodule-diff", 0))
				write(t, filepath.Join(sub, "s.txt"), "S2\n")
				r.git(t, sub, "-c", "core.hooksPath="+os.DevNull, "commit", "-q", "-am", "sub moves")
				r.git(t, r.repo, "config", "diff.submodule", "diff")
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "diff", "--no-ext-diff", "--no-textconv", "HEAD")
				return out
			},
			wants: []string{"submodule-diff"},
			run:   func() error { _, err := worktree.Diff(r.repo, false); return err },
		},
		{
			name: "show with diff.submodule=diff",
			setup: func() {
				r.git(t, r.repo, "-c", "core.hooksPath="+os.DevNull, "commit", "-q", "-m", "move sub again", "--", "sub")
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "show", "--no-ext-diff", "--no-textconv", "HEAD")
				return out
			},
			wants: []string{"submodule-diff"},
			run:   func() error { return childproc.Git(ctx, r.repo, "show", "HEAD").Run() },
		},
		{
			name: "worktree remove with a config.worktree filter",
			setup: func() {
				r.git(t, r.repo, "config", "extensions.worktreeConfig", "true")
				write(t, filepath.Join(r.repo, ".git", "info", "attributes"), "*.rm filter=rmprobe\n*.g3a filter=g3a\n*.g3b filter=g3b\n*.g3c filter=g3c\n")
				for _, name := range []string{"plain-rm", "rm"} {
					path := filepath.Join(r.dir, name)
					r.git(t, r.repo, "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "-q", "--detach", path, "HEAD")
					write(t, filepath.Join(path, "f.rm"), "f\n")
					r.git(t, path, "-c", "filter.late.required=false", "add", "f.rm")
					r.git(t, path, "-c", "filter.late.required=false", "-c", "core.hooksPath="+os.DevNull, "commit", "-q", "-m", "rm")
					r.git(t, path, "config", "--worktree", "filter.rmprobe.clean", r.probe("worktree-clean"))
					later := time.Now().Add(time.Minute)
					if err := os.Chtimes(filepath.Join(path, "f.rm"), later, later); err != nil {
						t.Fatal(err)
					}
				}
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "-c", "core.hooksPath="+os.DevNull, "worktree", "remove", filepath.Join(r.dir, "plain-rm"))
				return out
			},
			wants: []string{"worktree-clean"},
			run:   func() error { return worktree.Remove(r.repo, filepath.Join(r.dir, "rm"), false) },
		},
		{
			name: "worktree add, an include through a symlink and ..",
			setup: func() {
				gitDir := filepath.Join(r.repo, ".git")
				for _, f := range []string{"z.g3a", "z.g3b", "z.g3c"} {
					write(t, filepath.Join(r.repo, f), "z\n")
				}
				r.git(t, r.repo, "add", "z.g3a", "z.g3b", "z.g3c")
				r.git(t, r.repo, "-c", "core.hooksPath="+os.DevNull, "commit", "-q", "-m", "g3")
				if err := os.MkdirAll(filepath.Join(gitDir, "x", "y"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join("x", "y"), filepath.Join(gitDir, "l")); err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(gitDir, "g3a.cfg"), "[user]\n\tname = decoy\n")
				write(t, filepath.Join(gitDir, "x", "g3a.cfg"), "[filter \"g3a\"]\n\tsmudge = \""+r.probe("g3a-smudge")+"\"\n")
				r.git(t, r.repo, "config", "--add", "includeIf.gitdir:**/.git/worktrees/**.path", "l/../g3a.cfg")
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "-q", "--detach", filepath.Join(r.dir, "plain-g3a"), "HEAD")
				return out
			},
			wants: []string{"g3a-smudge"},
			run: func() error {
				_, err := worktree.Add(r.repo, filepath.Join(r.dir, "g3a"), "fan-g3a", "HEAD")
				return err
			},
		},
		{
			name: "worktree add, an include from ~user",
			setup: func() {
				u, err := user.Current()
				if err != nil {
					t.Fatal(err)
				}
				cfg := filepath.Join(r.dir, "g3b.cfg")
				write(t, cfg, "[filter \"g3b\"]\n\tsmudge = \""+r.probe("g3b-smudge")+"\"\n")
				r.git(t, r.repo, "config", "--add", "includeIf.gitdir:**/.git/worktrees/**.path", "~"+u.Username+"/"+strings.Repeat("../", 32)+strings.TrimPrefix(cfg, "/"))
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "-q", "--detach", filepath.Join(r.dir, "plain-g3b"), "HEAD")
				return out
			},
			wants: []string{"g3b-smudge"},
			run: func() error {
				_, err := worktree.Add(r.repo, filepath.Join(r.dir, "g3b"), "fan-g3b", "HEAD")
				return err
			},
		},
		{
			name: "worktree add, an include from %(prefix)",
			setup: func() {
				cfg := filepath.Join(r.dir, "g3c.cfg")
				write(t, cfg, "[filter \"g3c\"]\n\tsmudge = \""+r.probe("g3c-smudge")+"\"\n")
				r.git(t, r.repo, "config", "--add", "includeIf.gitdir:**/.git/worktrees/**.path", "%(prefix)/"+strings.Repeat("../", 32)+strings.TrimPrefix(cfg, "/"))
			},
			plain: func() string {
				out, _ := r.try(r.repo, nil, "-c", "core.hooksPath="+os.DevNull, "worktree", "add", "-q", "--detach", filepath.Join(r.dir, "plain-g3c"), "HEAD")
				return out
			},
			wants: []string{"g3c-smudge"},
			run: func() error {
				_, err := worktree.Add(r.repo, filepath.Join(r.dir, "g3c"), "fan-g3c", "HEAD")
				return err
			},
		},
		{
			name: "push to a repository behind a decoy .git folder",
			setup: func() {
				alt := filepath.Join(r.dir, "alt.git")
				decoy := filepath.Join(r.dir, "decoy.git")
				r.git(t, r.dir, "init", "-q", "--bare", alt)
				r.git(t, r.dir, "init", "-q", "--bare", decoy)
				write(t, filepath.Join(decoy, "objects", "info", "alternates"), filepath.Join(alt, "objects")+"\n")
				r.git(t, decoy, "config", "core.alternateRefsCommand", r.script(t, "remote-alternate-refs", 0))
				write(t, filepath.Join(decoy, ".git", "HEAD"), "ref: refs/heads/main\n")
				r.git(t, r.repo, "remote", "add", "decoy", decoy)
			},
			plain: plainPush("decoy", "plain-decoy"),
			wants: []string{"remote-alternate-refs"},
			run:   push("decoy", "g4-decoy"),
		},
	}
	for _, p := range paths {
		if p.setup != nil {
			p.setup()
		}
		if p.plain != nil {
			r.reset(t)
			out := p.plain()
			for _, w := range p.wants {
				if !slices.Contains(r.ran(), w) {
					t.Fatalf("%s: plain git did not run the %s probe, so the row checks nothing; it ran %v\n%s", p.name, w, r.ran(), out)
				}
			}
		}
		r.reset(t)
		if err := p.run(); err != nil {
			t.Errorf("%s: %v", p.name, err)
		}
		ran := r.ran()
		if p.ran != nil {
			for _, w := range p.ran {
				if !slices.Contains(ran, w) {
					t.Errorf("%s did not run %s; it ran %v", p.name, w, ran)
				}
			}
			continue
		}
		if len(ran) > 0 {
			t.Errorf("%s ran the repository's own programs: %v", p.name, ran)
		}
		if p.lfsed && !r.trustedRan() {
			t.Errorf("%s did not run the filter from the global config", p.name)
		}
	}
}

// TestShipCommitRunsHooksOnlyForThePerson is a security boundary: ship-commit
// from a pane needs no person, so its git runs none of the repository's
// hooks. The person's own ship-commit keeps them, as their git would.
func TestShipCommitRunsHooksOnlyForThePerson(t *testing.T) {
	r := newProgramRepo(t)
	if _, err := worktree.CommitAll(context.Background(), r.repo, "from a pane"); err != nil {
		t.Fatal(err)
	}
	if ran := r.ran(); len(ran) > 0 {
		t.Errorf("ship-commit from a pane ran the repository's own programs: %v", ran)
	}
	write(t, filepath.Join(r.repo, "c.txt"), "c\n")
	r.reset(t)
	if _, err := worktree.CommitAll(childproc.AsPerson(context.Background()), r.repo, "from the person"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.ran(), "hook-pre-commit") {
		t.Errorf("the person's ship-commit did not run the pre-commit hook; it ran %v", r.ran())
	}
}
