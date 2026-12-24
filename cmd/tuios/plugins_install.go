package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/pathroot"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const buildTimeout = 10 * time.Minute

type installOpts struct {
	ref, subdir                     string
	yes, noEnable, noBuild, replace bool
	grants                          []string
}

func newPluginsInstallCommand() *cobra.Command {
	var o installOpts
	cmd := &cobra.Command{
		Use:   "install [SOURCE]",
		Short: "Install, build and enable a plugin from git or a folder",
		Long: `Install a plugin, build it and enable it.

SOURCE is the name of a plugin of the tuios release, such as pr-status (give a folder of that name as ./pr-status), or owner/repo[/dir][@ref] on github.com, a git URL (https, ssh, git@host:path or file) with an optional @ref, host/path[@ref] as tuios plugins list shows it, or a folder on this machine. Without a ref, tuios uses the default branch. tuios writes the commit to plugins.lock in the config folder.

Without SOURCE, tuios installs each plugin in plugins.lock at its commit. It does not enable them.

tuios shows what the plugin runs and asks first. A plugin runs with your rights. Grants are not a sandbox. You need git.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return installFromLock(cmd, o)
			}
			return installPlugin(cmd, args[0], o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.ref, "ref", "", "The branch, tag or full commit to install. Same as SOURCE@REF")
	f.StringVar(&o.subdir, "subdir", "", "The plugin folder in the repository")
	f.BoolVarP(&o.yes, "yes", "y", false, "Install without the approval question")
	f.BoolVar(&o.noEnable, "no-enable", false, "Install and build, but do not enable")
	f.BoolVar(&o.noBuild, "no-build", false, "Do not run the build commands")
	f.BoolVar(&o.replace, "replace", false, "Replace an installed plugin with the same id from another source")
	f.StringSliceVar(&o.grants, "grant", nil, "Give the admin grant to a plugin that asks for it")
	return cmd
}

type pluginSource struct {
	local   string
	release string
	url     string
	ref     string
	subdir  string
}

func shownSource(src string) string {
	if name, ok := strings.CutPrefix(src, herdrplugin.ReleasePrefix); ok {
		return "the tuios release, plugin " + name
	}
	if s, ok := strings.CutPrefix(src, "https://"); ok {
		return strings.TrimSuffix(s, ".git")
	}
	return strings.TrimPrefix(src, herdrplugin.LocalPrefix)
}

func listedSource(e *herdrplugin.LockEntry) string {
	if name, ok := strings.CutPrefix(e.Source, herdrplugin.ReleasePrefix); ok {
		return name
	}
	s := shownSource(e.Source)
	if e.Subdir != "" && strings.HasPrefix(strings.ToLower(s), "github.com/") {
		s += "/" + e.Subdir
	}
	if e.Ref != "" && !e.Local() {
		s += "@" + e.Ref
	}
	return s
}

func parsePluginSource(arg string, o installOpts) (pluginSource, error) {
	var s pluginSource
	p := pathroot.ExpandHome(arg)
	_, statErr := os.Stat(p)
	if _, ok := firstParty[arg]; ok && statErr == nil {
		if _, err := runningTag(); err == nil {
			s.release = arg
			return s, nil
		}
	}
	if strings.HasPrefix(arg, ".") || strings.HasPrefix(arg, "~") || strings.HasPrefix(arg, "/") || filepath.IsAbs(p) || statErr == nil {
		if o.ref != "" || o.subdir != "" {
			return s, errors.New("--ref and --subdir need a git source. tuios uses a folder as it is")
		}
		var err error
		s.local, err = filepath.Abs(p)
		return s, err
	}
	if err := herdrplugin.CheckSource(arg); err != nil {
		return s, err
	}
	pathAt := 0
	if i := strings.Index(arg, "://"); i >= 0 {
		pathAt = i + 3 + strings.IndexByte(arg[i+3:]+"/", '/')
	} else if i := strings.IndexByte(arg, ':'); i >= 0 {
		pathAt = i + 1
	}
	body := arg
	if i := strings.IndexByte(arg[pathAt:], '@'); i >= 0 {
		body, s.ref = arg[:pathAt+i], arg[pathAt+i+1:]
	}
	parts := strings.Split(body, "/")
	host := pathAt == 0 && strings.Contains(parts[0], ".")
	gitHub := host && strings.EqualFold(parts[0], "github.com")
	switch {
	case pathAt > 0:
		s.url = body
	case host && !gitHub:
		s.url = "https://" + body
	default:
		if gitHub {
			parts = parts[1:]
			if len(parts) < 2 {
				return s, errfmt.Errorf("%q is not github.com/owner/repo", arg)
			}
		}
		if len(parts) < 2 {
			if _, ok := firstParty[arg]; ok {
				s.release = arg
				return s, nil
			}
			return s, errfmt.Errorf("tuios has no plugin catalog yet, so it cannot find %s. tuios plugins install takes these names: %s. For another plugin, give owner/repo, a git URL or a folder", arg, firstPartyNames())
		}
		for _, part := range parts[:2] {
			if part == "" || part == "." || part == ".." {
				return s, errfmt.Errorf("%q is not owner/repo", arg)
			}
		}
		s.url = "https://github.com/" + parts[0] + "/" + parts[1]
		s.subdir = strings.Join(parts[2:], "/")
	}
	if o.ref != "" {
		s.ref = o.ref
	}
	if o.subdir != "" {
		s.subdir = strings.Trim(o.subdir, "/")
	}
	if err := herdrplugin.CheckRef(s.ref); err != nil {
		return s, err
	}
	return s, herdrplugin.CheckSubdir(s.subdir)
}

const gitTimeout = 5 * time.Minute

func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	out, err := review.Git(ctx, dir, []string{"GIT_ALLOW_PROTOCOL=https:ssh:git:file"}, args...)
	if ctx.Err() != nil {
		return "", errfmt.Errorf("git %s did not finish in %s. Check the network and the source, then try again", args[0], gitTimeout)
	}
	if err != nil {
		if _, lerr := exec.LookPath("git"); lerr != nil { //tuios:allow-exec only checks that git is installed //tuios:allow-exec only checks that git is installed
			return "", errors.New("tuios plugins install needs git, and git is not on your PATH. Install git, then try again")
		}
		msg, _, _ := strings.Cut(err.Error(), "\n")
		return "", errors.New(msg)
	}
	return strings.TrimSpace(out), nil
}

var errFetchFailed = errors.New("tuios cannot get")

func fetchInto(dir, url, ref, subdir string, history bool) (commit, tree string, err error) {
	want := ref
	if want == "" {
		want = "HEAD"
	}
	rev := "FETCH_HEAD^{commit}"
	if herdrplugin.IsCommit(ref) {
		rev = ref + "^{commit}"
	}
	_, err = git("", "init", "-q", dir)
	if err == nil {
		_, err = git(dir, "remote", "add", "origin", url)
	}
	if err == nil {
		if history {
			_, err = git(dir, "fetch", "-q", "--filter=blob:none", "--no-tags", "--", "origin", want)
		} else {
			_, err = git(dir, "fetch", "-q", "--depth", "1", "--no-tags", "--", "origin", want)
		}
		if err != nil && herdrplugin.IsCommit(ref) {
			_, err = git(dir, "fetch", "-q", "--no-tags", "--", "origin", "+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*")
		}
	}
	if err != nil {
		return "", "", errfmt.Errorf("%w %s. Check the network, the URL and the ref: %w", errFetchFailed, shownSource(url), err)
	}
	if commit, err = git(dir, "rev-parse", "--verify", "-q", rev); err != nil {
		return "", "", errfmt.Errorf("the commit %.12s is not on %s", ref, shownSource(url))
	}
	treeOf := commit + "^{tree}"
	if subdir != "" {
		treeOf = commit + ":" + subdir
		if t, _ := git(dir, "cat-file", "-t", treeOf); t != "tree" {
			return "", "", errfmt.Errorf("the repository has no folder %s at %.12s", subdir, commit)
		}
	}
	if tree, err = git(dir, "rev-parse", "--verify", treeOf); err == nil {
		_, err = git(dir, "-c", "advice.detachedHead=false", "checkout", "-q", "--detach", commit)
	}
	return commit, tree, err
}

func loadInside(root, checkout string) (*herdrplugin.Plugin, error) {
	p, perr := herdrplugin.Load(root)
	if perr != nil {
		return nil, errfmt.Errorf("the plugin cannot be read: %s", perr.Msg)
	}
	if checkout != "" && !herdrplugin.Inside(p.ManifestPath, checkout) {
		return nil, errors.New("the plugin manifest is a link to a file outside the repository. tuios does not install it")
	}
	return p, nil
}

type installer struct {
	cmd        *cobra.Command
	out        io.Writer
	dirs       herdrplugin.Dirs
	cfg        config.PluginsConfig
	o          installOpts
	sig        *signals
	state      *herdrplugin.State
	configPath string
	history    bool
	ask        string
	verb       string
}

func newInstaller(cmd *cobra.Command, o installOpts) (*installer, func(), error) {
	configPath, err := pluginsConfigPath()
	if err != nil {
		return nil, nil, err
	}
	in := &installer{cmd: cmd, out: cmd.OutOrStdout(), configPath: configPath, o: o, sig: trapSignals()}
	managed := herdrplugin.DefaultDirs(configPath, nil).ManagedDir()
	release, err := herdrplugin.HoldLock(filepath.Join(managed, herdrplugin.InstallLockName))
	if err != nil {
		return nil, nil, err
	}
	if in.cfg, err = config.PluginsInFile(configPath); err == nil {
		in.dirs = herdrplugin.DefaultDirs(configPath, in.cfg.Dirs)
		in.state, err = herdrplugin.ReadState(in.dirs.StatePath())
	}
	if err != nil {
		release()
		return nil, nil, err
	}
	old, _ := filepath.Glob(filepath.Join(managed, herdrplugin.FetchPrefix+"*"))
	for _, d := range old {
		_ = os.RemoveAll(d)
	}
	return in, release, nil
}

func (in *installer) fetch(url, ref, subdir string) (string, *herdrplugin.LockEntry, *herdrplugin.Plugin, error) {
	work, err := os.MkdirTemp(in.dirs.ManagedDir(), herdrplugin.FetchPrefix)
	if err != nil {
		return "", nil, nil, err
	}
	e := &herdrplugin.LockEntry{Format: "herdr", Source: url, Ref: ref, Subdir: subdir}
	if e.Commit, e.Tree, err = fetchInto(work, url, ref, subdir, in.history); err != nil {
		return work, nil, nil, err
	}
	if ref != "" && !herdrplugin.IsCommit(ref) {
		e.Tag = fetchedTag(work)
	}
	root := filepath.Join(work, filepath.FromSlash(subdir))
	if !herdrplugin.HasManifest(root) {
		return work, nil, nil, errNoManifest(work, url, subdir)
	}
	p, err := loadInside(root, work)
	return work, e, p, err
}

func fetchedTag(work string) bool {
	data, err := os.ReadFile(filepath.Join(work, ".git", "FETCH_HEAD")) //nolint:gosec // the fetch folder tuios made
	if err != nil {
		return false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	fields := strings.Split(line, "\t")
	return len(fields) > 2 && strings.HasPrefix(fields[2], "tag '")
}

func errNoManifest(work, url, subdir string) error {
	where := "at the top of " + shownSource(url)
	if subdir != "" {
		where = "in the folder " + subdir + " of " + shownSource(url)
	}
	msg := fmt.Sprintf("there is no plugin manifest %s. Nothing was installed", where)
	listed, _ := git(work, "ls-files", "--", ":(glob)**/"+herdrplugin.NativeManifestName, ":(glob)**/"+herdrplugin.ManifestName)
	var folders []string
	for f := range strings.Lines(listed) {
		if dir := path.Dir(strings.TrimSpace(f)); !slices.Contains(folders, dir) {
			folders = append(folders, dir)
		}
	}
	if len(folders) == 0 {
		return errors.New(msg + ". Check that this repository holds a tuios plugin")
	}
	return errfmt.Errorf("%s. A manifest is in %s. Add --subdir %s", msg, shownArgv(strings.Join(folders[:min(5, len(folders))], ", ")), shownArgv(folders[0]))
}

func (in *installer) finish(e herdrplugin.LockEntry, p *herdrplugin.Plugin, fetched string) error {
	out := in.out
	e.Format, e.Grants = cmp.Or(p.Format, "herdr"), p.Grants
	if err := checkNativeAsks(p, in.o); err != nil {
		return err
	}
	pane := inPane()
	if pane {
		change := "install"
		if in.verb == "Updated" {
			change = "update"
		}
		source := shownSource(e.Source)
		if e.Commit != "" {
			source += " @ " + e.Commit
		}
		if err := paneConfirm(change, p.PluginID, p.PluginRoot, source); err != nil {
			return err
		}
	}
	if slices.Contains(e.Grants, "admin") && !pane {
		if err := confirmPerson(); err != nil {
			return err
		}
	}
	hash := herdrplugin.TrustHash(e.Source, p, e.Grants)
	hashChanged := e.Approved != "" && e.Approved != hash
	changed := hashChanged || in.ask != ""
	rel := ""
	if fetched != "" {
		rel = herdrplugin.NewDir(e)
	}
	fmt.Fprint(out, installPlan(p, e, in.dirs.PluginRoot(e, rel), in.o, cmp.Or(in.verb, "Installed")))
	tty := term.IsTerminal(int(os.Stdin.Fd()))
	if changed {
		if in.ask != "" {
			fmt.Fprintln(out, "\n"+in.ask)
		}
		if hashChanged {
			fmt.Fprintln(out, "\nThe plugin manifest is different from the approved one in plugins.lock.")
		}
		fmt.Fprintln(out, "tuios asks again, also with --yes.")
		if !tty && !pane {
			return errors.New("there is no terminal to ask in. Run the command in a terminal")
		}
	}
	ok, err := pane, error(nil)
	if !pane {
		ok, err = lookPrompt{yes: in.o.yes && !changed, tty: tty, in: bufio.NewReader(os.Stdin)}.confirm(out, "Continue?")
	}
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("the plugin is not installed. You did not approve it")
	}
	in.sig.busy(true)
	defer in.sig.busy(false)
	dir := ""
	if fetched != "" {
		dir = in.dirs.BuildDir(rel)
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return err
		}
		if err := herdrplugin.Rename(fetched, dir); err != nil {
			return err
		}
	}
	fail := func(err error) error {
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
		return err
	}
	root := in.dirs.PluginRoot(e, rel)
	if p, err = loadInside(root, dir); err != nil {
		return fail(err)
	}
	built := e.Release() || !slices.ContainsFunc(p.Build, func(b herdrplugin.Command) bool { return p.Supported(b.Platforms, "build") == nil })
	if !in.o.noBuild && !built {
		if err := runPluginBuild(in.sig.ctx, in.cmd, p, in.dirs); err != nil {
			return fail(errfmt.Errorf("%w. The plugin is not installed", err))
		}
		if p, err = loadInside(root, dir); err != nil {
			return fail(err)
		}
		if herdrplugin.TrustHash(e.Source, p, e.Grants) != hash {
			return fail(errors.New("the build changed the plugin manifest. The plugin is not installed"))
		}
		built = true
	}
	e.Approved = hash
	if dir != "" {
		st := in.state.Find(e.ID)
		if st == nil {
			in.state.Plugins = append(in.state.Plugins, herdrplugin.StateEntry{ID: e.ID})
			st = &in.state.Plugins[len(in.state.Plugins)-1]
		}
		if st.Dir != "" {
			st.PrevCommit, st.PrevDir = st.Commit, st.Dir
		}
		st.Commit, st.Dir, st.Built = e.Commit, rel, built
		if err := herdrplugin.WriteState(in.dirs.StatePath(), in.state); err != nil {
			return fail(err)
		}
	}
	if p.Format == herdrplugin.FormatTuios && !p.RunsNothing() {
		admin := slices.Contains(e.Grants, "admin")
		personErr := error(nil)
		if !pane {
			personErr = confirmPerson()
		}
		switch err := personErr; {
		case err == nil:
			if err := herdrplugin.Approve(in.dirs.ApprovalsPath(), p, e.Approved, admin); err != nil {
				return err
			}
		case errors.Is(err, errNoConfirmingDaemon) && !admin:
			fmt.Fprintf(out, "No tuios daemon runs to confirm that you run this command, so %s waits for your approval. tuios asks when you attach. You can also run tuios plugins approve %s.\n", e.ID, e.ID)
		default:
			return err
		}
	}
	lock, err := herdrplugin.ReadLock(in.dirs.LockPath())
	if err != nil {
		return err
	}
	if x := lock.Find(e.ID); x == nil || !reflect.DeepEqual(*x, e) {
		if err := herdrplugin.UpdateLock(in.dirs.LockPath(), func(l *herdrplugin.Lock) {
			if x := l.Find(e.ID); x != nil {
				*x = e
			} else {
				l.Plugins = append(l.Plugins, e)
			}
		}); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "%s %s", cmp.Or(in.verb, "Installed"), e.ID)
	if e.Commit != "" {
		fmt.Fprintf(out, " at %.12s", e.Commit)
	}
	fmt.Fprintln(out, ". plugins.lock pins it.")
	in.restart(e.ID, !in.o.noEnable, "", root, rel)
	return nil
}

func (in *installer) restart(id string, enable bool, unless, root, rel string) {
	params := map[string]any{"plugin_id": id, "unless_root": unless}
	res, running, err := pluginCall("plugin.restart", params, 30*time.Second)
	code := herdrCode(err)
	if code == "plugin_disabled" && enable {
		if _, _, err = pluginCall("plugin.enable", params, 10*time.Second); err == nil {
			fmt.Fprintf(in.out, "The plugin %s is enabled. It runs with your rights.\n", id)
			params["unless_root"] = root
			res, _, err = pluginCall("plugin.restart", params, 30*time.Second)
			code = herdrCode(err)
		}
	}
	switch {
	case err == nil && !running:
		if enable {
			if _, err := config.SetPluginEnabledInFile(in.configPath, id, true); err != nil {
				fmt.Fprintf(in.out, "tuios could not enable the plugin %s: %v.\n", id, err)
				return
			}
			fmt.Fprintf(in.out, "The plugin %s is enabled. It starts with the next tuios daemon.\n", id)
		}
	case err == nil:
		if res["restarted"] == true {
			fmt.Fprintf(in.out, "The plugin %s runs from the new folder.\n", id)
		}
	case code == "plugin_disabled":
		return
	case code == "plugin_not_found" || code == "unsupported":
		if enable {
			_, _ = config.SetPluginEnabledInFile(in.configPath, id, true)
		}
		fmt.Fprintf(in.out, "This tuios daemon is older than this command. Restart the tuios daemon to start the plugin %s.\n", id)
		return
	case code == "forbidden":
		fmt.Fprintf(in.out, "The plugin %s does not run: %v.\n", id, err)
		return
	default:
		fmt.Fprintf(in.out, "tuios could not restart the plugin %s: %v. Restart the tuios daemon, or run this command in a terminal outside tuios.\n", id, err)
		return
	}
	if rel == "" {
		return
	}
	var panes []string
	if list, ok := res["pane_roots"].([]any); ok {
		for _, r := range list {
			if s, ok := r.(string); ok {
				panes = append(panes, s)
			}
		}
	}
	in.collect(id, panes)
}

func (in *installer) collect(id string, panes []string) {
	keep := map[string]bool{}
	if st := in.state.Find(id); st != nil {
		keep[path.Base(st.Dir)], keep[path.Base(st.PrevDir)] = true, true
	}
	pdir := in.dirs.PluginDir(id)
	ents, _ := os.ReadDir(pdir)
	for _, d := range ents {
		folder := filepath.Join(pdir, d.Name())
		if !d.IsDir() || keep[d.Name()] || slices.ContainsFunc(panes, func(r string) bool { return herdrplugin.Inside(r, folder) }) {
			continue
		}
		_ = os.RemoveAll(folder)
	}
}

func herdrCode(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if i := strings.LastIndexByte(msg, '('); i >= 0 && strings.HasSuffix(msg, ")") {
		return msg[i+1 : len(msg)-1]
	}
	return "error"
}

type signals struct {
	ctx     context.Context
	mu      sync.Mutex
	working bool
}

func trapSignals() *signals {
	ctx, cancel := context.WithCancel(context.Background())
	s := &signals{ctx: ctx}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-ch
		cancel()
		s.mu.Lock()
		if !s.working {
			os.Exit(130)
		}
		s.mu.Unlock()
	}()
	return s
}

func (s *signals) busy(on bool) { s.mu.Lock(); s.working = on; s.mu.Unlock() }

func installPlugin(cmd *cobra.Command, arg string, o installOpts) error {
	src, err := parsePluginSource(arg, o)
	if err != nil {
		return err
	}
	in, release, err := newInstaller(cmd, o)
	if err != nil {
		return err
	}
	defer release()
	if src.release != "" {
		lock, err := herdrplugin.ReadLock(in.dirs.LockPath())
		if err != nil {
			return err
		}
		for _, le := range lock.Plugins {
			if le.Source == herdrplugin.ReleasePrefix+src.release {
				return errfmt.Errorf("the plugin %s is installed. Run tuios plugins update %s to move it to this tuios", le.ID, le.ID)
			}
		}
		return in.installFirstParty(src.release)
	}
	var e *herdrplugin.LockEntry
	var p *herdrplugin.Plugin
	fetched := ""
	if src.local != "" {
		if p, err = loadInside(src.local, ""); err != nil {
			return err
		}
		e = &herdrplugin.LockEntry{Format: "herdr", Source: herdrplugin.LocalPrefix + p.PluginRoot}
	} else {
		fmt.Fprintf(in.out, "tuios gets %s.\n", shownSource(src.url))
		fetched, e, p, err = in.fetch(src.url, src.ref, src.subdir)
		defer os.RemoveAll(fetched)
		if err != nil {
			return err
		}
	}
	e.ID = p.PluginID
	if err := herdrplugin.CheckLockEntry(*e); err != nil {
		return err
	}
	lock, err := herdrplugin.ReadLock(in.dirs.LockPath())
	if err != nil {
		return err
	}
	old := lock.Find(e.ID)
	if err := checkInstallConflict(herdrplugin.Discover(in.dirs, in.cfg.Enabled), old, *e, o.replace); err != nil {
		return err
	}
	if old != nil && old.Source == e.Source && old.Commit == e.Commit && old.Subdir == e.Subdir && !e.Local() && in.ready(*old) {
		fmt.Fprintf(in.out, "The plugin %s is already installed at %.12s.\n", e.ID, e.Commit)
		return nil
	}
	if old != nil && old.Source == e.Source && old.Subdir == e.Subdir && old.Ref == e.Ref && old.Commit != e.Commit && !e.Local() {
		return errfmt.Errorf("the plugin %s is installed from this source. Run tuios plugins update %s to see the new commits and move to them", e.ID, e.ID)
	}
	return in.finish(*e, p, fetched)
}

func (in *installer) ready(le herdrplugin.LockEntry) bool {
	rel, built, ok := in.state.Live(le)
	if !ok || !built || !dirExists(in.dirs.BuildDir(rel)) {
		return false
	}
	root := in.dirs.PluginRoot(le, rel)
	in.restart(le.ID, !in.o.noEnable, root, root, rel)
	return true
}

func checkInstallConflict(entries []herdrplugin.Entry, old *herdrplugin.LockEntry, e herdrplugin.LockEntry, replace bool) error {
	for _, x := range entries {
		if x.ID != e.ID || (x.Origin != herdrplugin.OriginConfig && x.Origin != herdrplugin.OriginTuios) {
			continue
		}
		if e.Local() && herdrplugin.SamePath(filepath.Dir(x.Path), strings.TrimPrefix(e.Source, herdrplugin.LocalPrefix)) {
			continue
		}
		return errfmt.Errorf("another plugin with the id %s is in %s. Unlink or remove it first", e.ID, filepath.Dir(x.Path))
	}
	if old != nil && (old.Source != e.Source || old.Subdir != e.Subdir) && !replace {
		return errfmt.Errorf("the plugin %s is installed from %s. To install it from %s, add --replace", e.ID, shownSource(old.Source), shownSource(e.Source))
	}
	return nil
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func shownArgv(argv ...string) string { return herdrplugin.ShownArgv(argv...) }

func grantsText(p *herdrplugin.Plugin) string {
	switch {
	case p.Format != herdrplugin.FormatTuios:
		return "It can call tuios with the default pane grants.\n" + grantsNote
	case len(p.Grants) == 0:
		return "It can call tuios only for what every pane may do.\n" + grantsNote
	}
	var b strings.Builder
	b.WriteString("It can call tuios with these grants, in every session:\n")
	for _, g := range p.Grants {
		fmt.Fprintf(&b, "  %-6s %s\n", g, herdrplugin.GrantMeaning(g))
	}
	b.WriteString(grantsNote)
	return b.String()
}

const grantsNote = "Grants are not a sandbox. The plugin can read your files and run any program as you.\n"

func planWord(verb string) string {
	if verb == "Updated" {
		return "Update"
	}
	return "Install"
}

func installPlan(p *herdrplugin.Plugin, e herdrplugin.LockEntry, folder string, o installOpts, verb string) string {
	var b strings.Builder
	f := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	f("\n%s %s %s (%s plugin)\n  from    %s", planWord(verb), p.PluginID, shownArgv(p.Version), cmp.Or(p.Format, "herdr"), shownSource(e.Source))
	if e.Commit != "" {
		ref := e.Ref
		if ref == "" {
			ref = "default branch"
		}
		f(" @ %s", ref)
		if e.Subdir != "" {
			f(", folder %s", e.Subdir)
		}
		f("\n  commit  %s", e.Commit)
	}
	f("\n  folder  %s\n", folder)
	for _, line := range herdrplugin.ReportText(herdrplugin.Report(p, e.Release())) {
		f("  %s\n", line)
	}
	head := "\nBuild commands (run now, in that folder, with your rights):\n"
	switch {
	case e.Release():
		head = "\nBuild commands (not run now, because the release has what they make):\n"
	case o.noBuild:
		head = "\nBuild commands (not run now, because of --no-build):\n"
	}
	for _, c := range p.Build {
		f("%s  %s", head, shownArgv(c.Command...))
		if p.Supported(c.Platforms, "build") != nil {
			f("   (not here: %s only)", strings.Join(p.EffectivePlatforms(c.Platforms), ", "))
		}
		f("\n")
		head = ""
	}
	f("\nRuns when enabled, outside every pane, with your rights:\n")
	runs := herdrplugin.RunsLines(p)
	if len(runs) == 0 {
		runs = []string{"nothing"}
	}
	for _, line := range runs {
		f("  %s\n", line)
	}
	f("\n%s", grantsText(p))
	if !o.noEnable {
		f("tuios enables the plugin after the install.\n")
	}
	return b.String()
}

func runPluginBuild(ctx context.Context, cmd *cobra.Command, p *herdrplugin.Plugin, dirs herdrplugin.Dirs) error {
	out, errw := cmd.OutOrStdout(), cmd.ErrOrStderr()
	logPath := filepath.Join(dirs.StateDir(p.PluginID), "build.log")
	log := io.Discard
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err == nil {
		if f, err := os.Create(logPath); err == nil { //nolint:gosec // the plugin's own state folder
			defer f.Close()
			log = f
		}
	}
	both := io.MultiWriter(out, log)
	ran := 0
	for _, b := range p.Build {
		if p.Supported(b.Platforms, "build") != nil {
			continue
		}
		fmt.Fprintf(both, "Running in %s: %s\n", p.PluginRoot, shownArgv(b.Command...))
		prog, perr := herdrplugin.ResolveProgram(b.Command[0], p.PluginRoot)
		if perr != nil {
			fmt.Fprintln(log, perr.Msg)
			return errfmt.Errorf("the build failed: %s. See %s", perr.Msg, logPath)
		}
		bctx, cancel := context.WithTimeout(ctx, buildTimeout)
		c := exec.Command(prog, b.Command[1:]...) //nolint:gosec // the person approved this build
		c.Dir = p.PluginRoot
		c.Stdout, c.Stderr = both, io.MultiWriter(errw, log)
		c.Env = buildEnv(os.Environ())
		c.WaitDelay = 5 * time.Second
		err := herdrplugin.RunTree(bctx, c)
		if errors.Is(bctx.Err(), context.DeadlineExceeded) {
			err = errfmt.Errorf("it ran for more than %v", buildTimeout)
		}
		cancel()
		if err != nil {
			fmt.Fprintln(log, err)
			return errfmt.Errorf("the build command failed: %v. See %s", err, logPath)
		}
		ran++
	}
	if ran == 0 {
		fmt.Fprintf(out, "The plugin %s has no build commands for this platform.\n", p.PluginID)
		return nil
	}
	fmt.Fprintf(out, "The plugin %s is built.\n", p.PluginID)
	return nil
}

func installFromLock(cmd *cobra.Command, o installOpts) error {
	o.noEnable = true
	in, release, err := newInstaller(cmd, o)
	if err != nil {
		return err
	}
	defer release()
	lock, err := herdrplugin.ReadLock(in.dirs.LockPath())
	if err != nil {
		return err
	}
	if len(lock.Plugins) == 0 {
		fmt.Fprintf(in.out, "%s lists no plugins. Run tuios plugins install SOURCE to install one.\n", in.dirs.LockPath())
		return nil
	}
	var failed []string
	for _, e := range lock.Plugins {
		if in.sig.ctx.Err() == nil {
			err = in.installPinned(e)
		}
		if err != nil || in.sig.ctx.Err() != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s: %v\n", e.ID, err)
			failed = append(failed, e.ID)
		}
	}
	if len(failed) > 0 {
		return errfmt.Errorf("these plugins are not installed: %s", strings.Join(failed, ", "))
	}
	return nil
}

func (in *installer) installPinned(e herdrplugin.LockEntry) error {
	if err := herdrplugin.CheckLockEntry(e); err != nil {
		return err
	}
	if e.Local() {
		fmt.Fprintf(in.out, "%s uses the folder %s. tuios does not get it.\n", e.ID, in.dirs.PluginRoot(e, ""))
		return nil
	}
	if in.ready(e) {
		fmt.Fprintf(in.out, "%s is installed at %.12s.\n", e.ID, e.Commit)
		return nil
	}
	if e.Release() {
		return in.pinnedRelease(e)
	}
	fmt.Fprintf(in.out, "tuios gets %s at %.12s.\n", shownSource(e.Source), e.Commit)
	fetched, got, p, err := in.fetch(e.Source, e.Commit, e.Subdir)
	defer os.RemoveAll(fetched)
	if err != nil {
		return errfmt.Errorf("%w. If the pinned commit is gone, install the plugin again from its source", err)
	}
	if p.PluginID != e.ID {
		return errfmt.Errorf("the commit names the plugin %s, not %s", p.PluginID, e.ID)
	}
	e.Tree = got.Tree
	return in.finish(e, p, fetched)
}

func checkNativeAsks(p *herdrplugin.Plugin, o installOpts) error {
	if slices.Contains(p.Grants, "admin") && !slices.Contains(o.grants, "admin") {
		return errfmt.Errorf("%s asks for the admin grant, which reaches every pane and verb. To give it, run the command again with --grant admin", p.PluginID)
	}
	return nil
}

var errNoConfirmingDaemon = errors.New("tuios asks its daemon to confirm that you run this command, and no daemon runs. Run tuios start-server, then run the command again")

func confirmPerson() error {
	socks, err := liveDaemonSockets()
	if err != nil {
		return err
	}
	if len(socks) == 0 {
		return errNoConfirmingDaemon
	}
	for _, sock := range socks {
		client, err := session.DialVerbClientAt(sock, version)
		if err != nil {
			return errfmt.Errorf("tuios could not ask the daemon at %s to confirm that you run this command: %w", sock, err)
		}
		_, err = client.CallWithTimeout("attach-presence", nil, 5*time.Second)
		_ = client.Close()
		if err != nil {
			return errfmt.Errorf("only you, from a terminal outside tuios, can approve a plugin. The daemon said: %s", printableText(err.Error()))
		}
	}
	return nil
}

func printableText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, s)
}
