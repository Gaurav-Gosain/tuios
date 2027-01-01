package session

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/adrg/xdg"
)

var linkDenyCredentialHome = []string{
	".ssh",
	".gnupg",
	".config/tuios",
	".local/state/tuios",
	".local/share/tuios",
	"Library/Application Support/tuios",
	".config/systemd",
	".config/environment.d",
	".config/fish",
	".config/git",
	".config/zsh",
	".config/gcloud",
	".config/tuios-web",
	".git-credentials",
	".gitconfig",
	".netrc",
	".aws",
	".azure",
	".kube",
	".password-store",
	".pam_environment",
	".profile",
	".bash_profile",
	".bash_login",
	".bash_logout",
	".bashrc",
	".bashrc.d",
	".zshenv",
	".zprofile",
	".zshrc",
	".zlogin",
	".zlogout",
	".cshrc",
	".tcshrc",
	".kshrc",
	".mkshrc",
	".xprofile",
	".xsession",
	".xinitrc",
	".inputrc",
	"Documents/PowerShell",
	"Documents/WindowsPowerShell",
	".claude.json",
	".config/sops/age",
	"Library/Application Support/sops/age",
	"AppData/Roaming/sops/age",
	".local/share/atuin",
	".config/atuin",
	".ollama/id_ed25519",
	".gemini/.env",
	".qwen/.env",
	".hermes/.env",
	"AppData/Local/hermes/.env",
}

var linkDenyWriteOnlyHome = []string{
	".config/autostart",
	"Library/LaunchAgents",
	"Library/LaunchDaemons",
	".docker",
	".claude",
	".codex",
	".config/gh",
	".gemini",
	".config/opencode",
	".config/amp",
	".copilot",
	".config/crush",
	".cursor",
	".config/devin",
	"AppData/Roaming/devin",
	".factory",
	".grok",
	".hermes",
	"AppData/Local/hermes",
	".config/kilo",
	".kimi-code",
	".pi/agent",
	".omp/agent",
	".qoder",
	".qwen",
	"AppData/Roaming/Microsoft/Windows/Start Menu/Programs/Startup",
}

var linkDenyHome = slices.Concat(linkDenyCredentialHome, linkDenyWriteOnlyHome)

var linkDenyAbsolute = []string{
	"/var/spool/cron",
	"/var/at/tabs",
	"/var/cron/tabs",
	"/proc",
}

var linkReadDenyAbsolute = []string{
	"/proc",
}

var linkReadDenyHome = slices.Concat(linkDenyCredentialHome, linkReadDenyOnlyHome)

var linkReadDenyOnlyHome = []string{
	".docker/config.json",
	".config/gh/hosts.yml",
	"Library/Keychains",
	".claude/.credentials.json",
	".config/claude/.credentials.json",
	".codex/auth.json",
	".npmrc",
	".pypirc",
	".gem/credentials",
	".cargo/credentials",
	".cargo/credentials.toml",
	".vault-token",
	".pgpass",
	".my.cnf",
	".terraform.d/credentials.tfrc.json",
	".config/rclone",
	".config/hub",
	".config/op",
	".local/share/keyrings",
	".bash_history",
	".zsh_history",
	".zhistory",
	".histfile",
	".sh_history",
	".local/share/fish/fish_history",
	".python_history",
	".node_repl_history",
	".psql_history",
	".mysql_history",
	".sqlite_history",
	".lesshst",
	".viminfo",
	".local/state/nvim/shada",
	".local/share/zsh/history",
	".local/state/zsh/history",
	".mozilla",
	".config/google-chrome",
	".config/chromium",
	".config/BraveSoftware",
	".config/microsoft-edge",
	"Library/Application Support/Google/Chrome",
	"Library/Application Support/Firefox",
	"Library/Application Support/BraveSoftware",
	"Library/Cookies",
	"Library/Safari",
	"snap/firefox/common/.mozilla",
	"snap/chromium/common/chromium",
	"snap/thunderbird/common/.thunderbird",
	".var/app",
	".thunderbird",
	"Library/Thunderbird",
	".config/Code",
	"Library/Application Support/Code",
	".config/Cursor",
	"Library/Application Support/Cursor",
	"AppData/Roaming/Cursor",
	".config/Signal",
	"Library/Application Support/Signal",
	".config/discord",
	"Library/Application Support/discord",
	".config/Slack",
	"Library/Application Support/Slack",
	".local/share/TelegramDesktop",
	".bitcoin",
	".electrum",
	".ethereum",
	".monero",
	".litecoin",
	".config/solana",
	".config/Exodus",
	"Library/Application Support/Bitcoin",
	"Library/Application Support/Exodus",
	"Library/Application Support/Electrum",
	"AppData/Roaming/Bitcoin",
	"AppData/Roaming/Electrum",
	"AppData/Roaming/Exodus",
	".config/Nault",
	"Library/Application Support/Nault",
	"AppData/Roaming/Nault",
	"Library/Nano",
	"AppData/Local/Nano",
	".config/Bitwarden",
	".config/1Password",
	".config/github-copilot",
	".gemini/oauth_creds.json",
	".gemini/mcp-oauth-tokens.json",
	".local/share/opencode/auth.json",
	".local/share/opencode/mcp-auth.json",
	".qwen/oauth_creds.json",
	".local/share/kilo/auth.json",
	".local/share/kilo/mcp-auth.json",
	".pi/agent/auth.json",
	".omp/agent/agent.db",
	".omp/agent/agent.db-wal",
	".local/share/amp/secrets.json",
	".copilot/config.json",
	".cursor/mcp.json",
	".oci",
	".config/doctl",
	"Library/Application Support/doctl",
	"AppData/Roaming/doctl",
	".config/ngrok",
	"Library/Application Support/ngrok",
	"AppData/Local/ngrok",
	".ngrok2",
	"AppData/Roaming/Microsoft/Credentials",
	"AppData/Local/Microsoft/Credentials",
	"AppData/Roaming/Microsoft/Protect",
}

type fileFS struct {
	copyPath bool
	stage    *os.Root
	part     string
	root     *os.Root
	dir      string
	link     bool
	rd       *realDirs

	denied func(path string, change bool) bool
	held   *heldDir
}

type heldDir struct {
	mu  sync.Mutex
	rel string
	dir *os.Root
}

func (h *heldDir) at(root *os.Root, rel string, do func(dir *os.Root, base string) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if parent := filepath.Dir(rel); h.dir == nil || h.rel != parent {
		dir, _, err := pathroot.OpenParent(root, rel)
		if err != nil {
			return err
		}
		h.closeLocked()
		h.dir, h.rel = dir, parent
	}
	return do(h.dir, filepath.Base(rel))
}

func (h *heldDir) closeLocked() {
	if h.dir != nil {
		_ = h.dir.Close()
		h.dir = nil
	}
}

func (f fileFS) commitMode(perm uint32) os.FileMode {
	m := os.FileMode(perm & 0o777)
	if f.link {
		m &^= os.FileMode(processUmask) | 0o022
	}
	return m
}

func (f fileFS) rel(path string) (string, error) {
	r, ok := pathroot.Within(f.dir, path)
	if !ok {
		return "", &fs.PathError{Op: "write", Path: path, Err: fs.ErrPermission}
	}
	return r, nil
}

func (f fileFS) at(path string, do func(dir *os.Root, base string) error) error {
	return f.in(path, true, do)
}

func (f fileFS) look(path string, do func(dir *os.Root, base string) error) error {
	return f.in(path, false, do)
}

func (f fileFS) in(path string, change bool, do func(dir *os.Root, base string) error) error {
	if f.stage != nil && path == f.part {
		return do(f.stage, filepath.Base(path))
	}
	r, err := f.rel(path)
	if err != nil {
		return err
	}
	if f.held == nil {
		return do(f.root, r)
	}
	if err := f.deniedNow(path, change); err != nil {
		return err
	}
	return f.held.at(f.root, r, do)
}

var errLinkDenied = errors.New("tuios does not let a linked machine change this path")

func (f fileFS) deniedNow(path string, change bool) error {
	if f.denied != nil && f.denied(path, change) {
		return &fs.PathError{Op: "write", Path: path, Err: errLinkDenied}
	}
	return nil
}

func (f fileFS) atFile(path string, change bool, do func(dir *os.Root, base string) error) error {
	return f.in(path, change, func(dir *os.Root, base string) error {
		if f.held != nil {
			if li, err := dir.Lstat(base); err != nil {
				return err
			} else if li.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				return &fs.PathError{Op: "write", Path: path, Err: pathroot.ErrLink}
			}
		}
		return do(dir, base)
	})
}

func (f fileFS) OpenFile(path string, flag int, perm os.FileMode) (file *os.File, err error) {
	if f.root == nil {
		return os.OpenFile(path, flag, perm)
	}
	change := flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0
	err = f.in(path, change, func(dir *os.Root, base string) error {
		if f.held != nil {
			file, err = pathroot.OpenFileIn(dir, base, flag, perm)
		} else {
			file, err = dir.OpenFile(base, flag, perm)
		}
		return err
	})
	return file, err
}

func (f fileFS) Lstat(path string) (fi fs.FileInfo, err error) {
	if f.root == nil {
		return os.Lstat(path)
	}
	err = f.look(path, func(dir *os.Root, base string) error {
		fi, err = dir.Lstat(base)
		return err
	})
	return fi, err
}

func (f fileFS) Stat(path string) (fi fs.FileInfo, err error) {
	if f.root == nil {
		return os.Stat(path)
	}
	err = f.atFile(path, false, func(dir *os.Root, base string) error {
		fi, err = dir.Stat(base)
		return err
	})
	return fi, err
}

func (f fileFS) Chmod(path string, mode os.FileMode) error {
	if f.root == nil {
		return os.Chmod(path, mode)
	}
	return f.atFile(path, true, func(dir *os.Root, base string) error { return dir.Chmod(base, mode) })
}

func (f fileFS) Chtimes(path string, at, mt time.Time) error {
	if f.root == nil {
		return os.Chtimes(path, at, mt)
	}
	return f.atFile(path, true, func(dir *os.Root, base string) error { return dir.Chtimes(base, at, mt) })
}

func (f fileFS) Rename(from, to string) error {
	if f.root == nil {
		return os.Rename(from, to)
	}
	a, err := f.rel(from)
	if err != nil {
		return err
	}
	b, err := f.rel(to)
	if err != nil {
		return err
	}
	if f.held == nil {
		return f.root.Rename(a, b)
	}
	if err := cmp.Or(f.deniedNow(from, true), f.deniedNow(to, true)); err != nil {
		return err
	}
	if filepath.Dir(a) == filepath.Dir(b) {
		return f.held.at(f.root, a, func(dir *os.Root, base string) error { return dir.Rename(base, filepath.Base(b)) })
	}
	return pathroot.Rename(f.root, a, b)
}

func (f fileFS) Remove(path string) error {
	if f.root == nil {
		return os.Remove(path)
	}
	return f.at(path, func(dir *os.Root, base string) error { return dir.Remove(base) })
}

func (f fileFS) RemoveAll(path string) error {
	if f.root == nil {
		return os.RemoveAll(path)
	}
	return f.at(path, func(dir *os.Root, base string) error { return dir.RemoveAll(base) })
}

func (f fileFS) MkdirAll(path string, perm os.FileMode) error {
	if f.root == nil {
		return os.MkdirAll(path, perm)
	}
	r, err := f.rel(path)
	if err != nil {
		return err
	}
	if r == "." {
		return nil
	}
	if f.held == nil {
		return f.root.MkdirAll(r, perm)
	}
	if err := f.deniedNow(path, false); err != nil {
		return err
	}
	if f.held.at(f.root, filepath.Join(r, "_"), func(*os.Root, string) error { return nil }) == nil {
		return nil
	}
	return pathroot.MkdirAll(f.root, r, perm)
}

//go:noinline
func (f fileFS) Close() {
	if f.stage != nil && (f.rd == nil || f.rd.stage != f.stage) {
		_ = f.stage.Close()
	}
	if f.held != nil {
		f.held.mu.Lock()
		f.held.closeLocked()
		f.held.mu.Unlock()
	}
	if f.root != nil {
		_ = f.root.Close()
	}
}

var foldPaths = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

func foldKey(p string) string {
	if runtime.GOOS == "windows" {
		p = trimWindowsNames(p)
	}
	p = nfdString(p)
	var b strings.Builder
	b.Grow(len(p))
	for _, r := range p {
		switch r {
		case 0x00AD, 0xFEFF, 0x200B, 0x200C, 0x200D:
			continue
		}
		b.WriteRune(foldRune(r))
	}
	return b.String()
}

func trimWindowsNames(p string) string {
	parts := strings.Split(p, string(filepath.Separator))
	for i, part := range parts {
		if part == "." || part == ".." {
			continue
		}
		if t := strings.TrimRight(part, ". "); t != "" {
			parts[i] = t
		}
	}
	return strings.Join(parts, string(filepath.Separator))
}

func foldRune(r rune) rune {
	m := r
	for c := unicode.SimpleFold(r); c != r; c = unicode.SimpleFold(c) {
		if c < m {
			m = c
		}
	}
	return m
}

func pathUnder(p, dir string) bool {
	if foldPaths {
		p, dir = foldKey(p), foldKey(dir)
	}
	if p == dir {
		return true
	}
	return strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

func denyUnder(p, dir string) bool {
	p, dir = foldKey(p), foldKey(dir)
	if p == dir {
		return true
	}
	return strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

func realPath(p string) string {
	rest := ""
	cur := p
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			r = trimDataVolume(r)
			if rest == "" {
				return r
			}
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func realParent(p string) string {
	dir, base := filepath.Split(p)
	if base == "" {
		return realPath(p)
	}
	return filepath.Join(realPath(filepath.Clean(dir)), base)
}

func homeFiles(policy config.LinkPolicy) bool {
	return policy.FilesRoots == nil && policy.Allows(config.LinkAllowFiles) && (policy.Allows(config.LinkAllowWrite) || policy.Allows(config.LinkAllowOpen))
}

func personalFiles(cs *connState, policy config.LinkPolicy) bool {
	return cs != nil && cs.linkHuman && homeFiles(policy) && policy.Allows(config.LinkAllowWrite)
}

func homeHidden(p, home string) bool {
	if home == "" {
		return false
	}
	rel, ok := pathroot.Within(foldKey(home), foldKey(p))
	if !ok || rel == "." {
		return false
	}
	return strings.HasPrefix(rel, ".")
}

func gitControl(p string) bool {
	for part := range strings.SplitSeq(foldKey(p), string(filepath.Separator)) {
		if part == ".GIT" {
			return true
		}
	}
	return false
}

func volumeRoot(p string) string {
	return filepath.VolumeName(p) + string(filepath.Separator)
}

func linkRootPaths(policy config.LinkPolicy) []string {
	raw := policy.FilesRoots
	if raw == nil {
		if def := config.DefaultFilesRoot(); def != "" {
			raw = []string{def}
		}
	}
	return linkPathsOf(raw)
}

func linkPathsOf(raw []string) []string {
	home, _ := os.UserHomeDir()
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		p := r
		switch {
		case p == "~":
			p = home
		case strings.HasPrefix(p, "~/"):
			p = filepath.Join(home, p[2:])
		}
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		real := realPath(filepath.Clean(p))
		if !slices.Contains(out, real) {
			out = append(out, real)
		}
	}
	return out
}

func (d *Daemon) linkWriteRoots(policy config.LinkPolicy) (home string, roots []string) {
	if h, err := os.UserHomeDir(); err == nil {
		home = realPath(filepath.Clean(h))
	}
	if homeFiles(policy) && home != "" {
		roots = []string{home}
	} else {
		roots = append(roots, linkRootPaths(policy)...)
	}
	if drop, err := d.dropRoot(); err == nil {
		roots = append(roots, realPath(drop))
	}
	return home, roots
}

type linkPrivate struct {
	sock, drop string
}

// DeniedPath says that a program on another machine may not read path, or not
// change it when write is set, whatever folders it was given. The path holds
// keys, credentials, shell start files or the state of tuios.
func DeniedPath(path string, write bool) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return true
	}
	raw := filepath.Clean(home)
	for _, p := range []string{path, realPath(path)} {
		for _, h := range []string{raw, realPath(raw)} {
			if !plainLinkPath(p) || write && linkDenied(p, h, linkPrivate{}) || !write && linkReadDenied(p, h, linkPrivate{}) {
				return true
			}
		}
	}
	return false
}

func (d *Daemon) linkPrivateDirs() linkPrivate {
	if d == nil || d.manager == nil {
		return linkPrivate{}
	}
	return linkPrivateFor(d.manager.SocketPath())
}

func linkPrivateFor(socketPath string) linkPrivate {
	if socketPath == "" {
		return linkPrivate{}
	}
	sock := realPath(filepath.Clean(filepath.Dir(socketPath)))
	lp := linkPrivate{sock: sock, drop: filepath.Join(sock, "drop")}
	if serverscope.Name() != "" {
		lp.sock = filepath.Dir(filepath.Dir(sock))
	}
	return lp
}

type denyKeys []denyKey

type denyKey struct{ key, dir string }

func newDenyKey(p string) denyKey {
	k := foldKey(p)
	return denyKey{key: k, dir: strings.TrimSuffix(k, string(filepath.Separator)) + string(filepath.Separator)}
}

func makeDenyKeys(list []string) denyKeys {
	out := make(denyKeys, 0, 2*len(list))
	for _, d := range list {
		out = append(out, newDenyKey(d), newDenyKey(realPath(d)))
	}
	return out
}

func (a denyKey) under(b denyKey) bool {
	return a.key == b.key || strings.HasPrefix(a.key, b.dir)
}

func (k denyKeys) holds(p string) bool {
	fp := newDenyKey(p)
	for _, c := range k {
		if fp.under(c) || c.under(fp) {
			return true
		}
	}
	return false
}

func (k denyKeys) covers(p string) bool {
	fp := newDenyKey(p)
	for _, item := range k {
		if fp.under(item) {
			return true
		}
	}
	return false
}

const denyKeysTTL = 2 * time.Second

var denyKeysCache struct {
	sync.Mutex
	m map[string]denyKeysEntry
}

type denyKeysEntry struct {
	at   time.Time
	keys denyKeys
}

func cachedDenyKeys(key string, list func() []string) denyKeys {
	denyKeysCache.Lock()
	e, ok := denyKeysCache.m[key]
	denyKeysCache.Unlock()
	if ok && time.Since(e.at) < denyKeysTTL {
		return e.keys
	}
	keys := makeDenyKeys(list())
	denyKeysCache.Lock()
	if denyKeysCache.m == nil {
		denyKeysCache.m = map[string]denyKeysEntry{}
	}
	denyKeysCache.m[key] = denyKeysEntry{at: time.Now(), keys: keys}
	denyKeysCache.Unlock()
	return keys
}

func linkDenied(p, home string, lp linkPrivate) bool {
	return linkDenyKeys(p, home, lp).holds(p)
}

func linkDenyKeys(p, home string, lp linkPrivate) denyKeys {
	withSock := lp.sock != "" && (lp.drop == "" || !denyUnder(p, lp.drop))
	key := "write\x00" + home + "\x00" + lp.sock + "\x00" + strconv.FormatBool(withSock)
	return cachedDenyKeys(key, func() []string {
		var list []string
		if home != "" {
			for _, rel := range linkDenyHome {
				list = append(list, filepath.Join(home, filepath.FromSlash(rel)))
			}
		}
		for _, dir := range linkDenyAbsolute {
			list = append(list, filepath.FromSlash(dir))
		}
		list = append(list, tuiosOwnDirs()...)
		if withSock {
			list = append(list, lp.sock)
		}
		return list
	})
}

func tuiosOwnDirs() []string {
	var list []string
	for _, dir := range []string{xdg.ConfigHome, serverscope.BaseStateHome(), xdg.DataHome} {
		if dir != "" {
			list = append(list, filepath.Join(realPath(dir), "tuios"))
		}
	}
	if base := serverscope.BaseStateHome(); base != "" {
		list = append(list, filepath.Join(realPath(base), serverscope.StateDirName))
	}
	return list
}

func linkReadDenied(p, home string, lp linkPrivate) bool {
	if home != "" && denyUnder(p, filepath.Join(home, ".ssh")) && strings.HasSuffix(strings.ToLower(p), ".pub") {
		return false
	}
	withSock := lp.sock != "" && (lp.drop == "" || !denyUnder(p, lp.drop))
	key := "read\x00" + home + "\x00" + lp.sock + "\x00" + strconv.FormatBool(withSock)
	return cachedDenyKeys(key, func() []string {
		var list []string
		if home != "" {
			for _, rel := range linkReadDenyHome {
				list = append(list, filepath.Join(home, filepath.FromSlash(rel)))
			}
		}
		list = append(list, tuiosOwnDirs()...)
		for _, dir := range linkReadDenyAbsolute {
			list = append(list, filepath.FromSlash(dir))
		}
		if withSock {
			list = append(list, lp.sock)
		}
		return list
	}).covers(p)
}

func plainLinkPath(p string) bool {
	if runtime.GOOS != "windows" {
		return true
	}
	vol := filepath.VolumeName(p)
	if len(vol) != 2 || vol[1] != ':' {
		return false
	}
	return !strings.ContainsAny(p[len(vol):], ":?*")
}

func (d *Daemon) checkLinkRead(cs *connState, path string) *verbError {
	if cs == nil || !cs.viaLink {
		return nil
	}
	home := ""
	if h, err := os.UserHomeDir(); err == nil {
		home = realPath(filepath.Clean(h))
	}
	real := realPath(path)
	lp := d.linkPrivateDirs()
	policy := d.linkPolicy(cs)
	if policy.FilesReadRoots != nil && plainLinkPath(path) {
		writeRoots := linkRootPaths(policy)
		if drop, err := d.dropRoot(); err == nil {
			writeRoots = append(writeRoots, realPath(drop))
		}
		roots := append(linkPathsOf(policy.FilesReadRoots), writeRoots...)
		found := false
		for _, r := range roots {
			if pathUnder(real, r) {
				found = true
				break
			}
		}
		if !found {
			LogBasic("Link %s (peer %q) refused a file read of %s: outside the read roots", cs.clientID, policy.Peer, path)
			return d.linkReadRootsError(policy, home, path)
		}
	}
	if !plainLinkPath(path) || !plainLinkPath(real) || linkReadDenied(real, home, lp) || linkReadDenied(path, home, lp) {
		peer := policy.Peer
		if peer == "" {
			peer = "A linked machine"
		}
		LogBasic("Link %s (peer %q) refused a file read of %s: the path is in the read deny list", cs.clientID, peer, path)
		return verbErrDetail(ErrVerbForbidden, peer+" cannot read "+echoName(tildePath(path, home))+" on this machine. tuios does not let a linked machine read keys or credentials.", "Nothing was read.")
	}
	return nil
}

func (d *Daemon) openLinkRead(cs *connState, path string) (f *os.File, fi fs.FileInfo, verr *verbError, err error) {
	if verr := d.checkLinkRead(cs, path); verr != nil {
		return nil, nil, verr, nil
	}
	f, fi, err = openRegular(path)
	if err != nil || cs == nil || !cs.viaLink {
		return f, fi, nil, err
	}
	if verr := d.checkOpenedForLink(cs, f, path); verr != nil {
		_ = f.Close()
		return nil, nil, verr, nil
	}
	return f, fi, nil, nil
}

func (d *Daemon) checkOpenedForLink(cs *connState, f *os.File, path string) *verbError {
	return d.checkOpenedSource(cs, f, path, nil)
}

func (d *Daemon) checkOpenedSource(cs *connState, f *os.File, path string, tree *fileFS) *verbError {
	if real, ok := fdPath(f); ok {
		if verr := d.checkLinkRead(cs, real); verr != nil {
			return verr
		}
	}
	if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() {
		if n, err := fileLinks(f); err != nil || n > 1 && (tree == nil || !d.allNamesReadable(cs, tree, f, fi, n)) {
			policy := d.linkPolicy(cs)
			LogBasic("Link %s (peer %q) refused a file read of %s: the file has %d names", cs.clientID, policy.Peer, path, n)
			return verbErrDetail(ErrVerbForbidden, peerName(policy.Peer)+" cannot read "+echoName(path)+". A hard link may be outside the source folder. Copy the file to a new file first. Then share that file.", "The copy must check every name to protect private files.")
		}
	}
	return nil
}

func (d *Daemon) linkWalkRoot(cs *connState, path string) (string, *verbError) {
	if verr := d.checkLinkRead(cs, path); verr != nil {
		return "", verr
	}
	if cs == nil || !cs.viaLink {
		return path, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return path, nil
	}
	defer func() { _ = f.Close() }()
	real, ok := fdPath(f)
	if !ok {
		return path, nil
	}
	if verr := d.checkLinkRead(cs, real); verr != nil {
		return "", verr
	}
	return real, nil
}

func (d *Daemon) linkWalkDenied(cs *connState) func(string) bool {
	if cs == nil || !cs.viaLink {
		return nil
	}
	home := ""
	if h, err := os.UserHomeDir(); err == nil {
		home = realPath(filepath.Clean(h))
	}
	lp := d.linkPrivateDirs()
	return func(p string) bool {
		return !plainLinkPath(p) || linkReadDenied(p, home, lp)
	}
}

func (d *Daemon) linkReadRootsError(policy config.LinkPolicy, home, path string) *verbError {
	roots := append(linkPathsOf(policy.FilesReadRoots), linkRootPaths(policy)...)
	hint := "Ask the sender to share the file."
	if len(roots) > 0 {
		hint = "Choose " + echoName(tildePath(roots[0], home)) + " from files_read_roots or files_roots."
	}
	return newVerbError(ErrVerbForbidden, peerName(policy.Peer)+" cannot read "+echoName(tildePath(path, home))+". "+hint)
}

func (d *Daemon) linkWriteFS(cs *connState, paths ...string) (fileFS, *verbError) {
	return d.linkWriteFSIn(cs, nil, paths...)
}

func (d *Daemon) linkWriteFSIn(cs *connState, rd *realDirs, paths ...string) (fileFS, *verbError) {
	return d.openWriteRoots(cs, rd, "", paths...)
}

func (d *Daemon) protectedFile(cs *connState, path string) string {
	if cs == nil || !cs.viaLink || !personalFiles(cs, d.linkPolicy(cs)) {
		return ""
	}
	home, _ := os.UserHomeDir()
	real := realParent(path)
	lp := d.linkPrivateDirs()
	if !plainLinkPath(real) || realPath(path) != real || denyUnder(real, lp.sock) && lp.sock != "" {
		return ""
	}
	for _, dir := range append(tuiosOwnDirs(), linkDenyAbsolute...) {
		if denyUnder(real, dir) {
			return ""
		}
	}
	if gitControl(real) || linkDenyKeys(real, realPath(home), lp).covers(real) {
		return real
	}
	return ""
}

func (d *Daemon) openWriteRoots(cs *connState, rd *realDirs, confirmed string, paths ...string) (fileFS, *verbError) {
	if cs == nil || !cs.viaLink {
		return fileFS{}, nil
	}
	policy := d.linkPolicy(cs)
	home, roots := rd.writeRoots(d, policy)
	peer := policy.Peer
	if peer == "" {
		peer = "A linked machine"
	}
	personal := personalFiles(cs, policy)
	if confirmed != "" && (!personal || len(paths) != 1 || d.protectedFile(cs, paths[0]) != confirmed) {
		return fileFS{}, newVerbError(ErrVerbForbidden, "The protected path changed. Start the copy again.")
	}
	restricted := homeFiles(policy) && !personal
	rawHome, _ := os.UserHomeDir()
	hidden := func(p string) bool {
		return restricted && (homeHidden(p, home) || homeHidden(p, rawHome) || gitControl(p))
	}
	lp := rd.privateDirs(d)
	chosen := ""
	for _, p := range paths {
		real := rd.parent(p)
		resolved := rd.path(p)
		if !plainLinkPath(p) || !plainLinkPath(real) || hidden(p) || hidden(real) || hidden(resolved) || confirmed == "" && (personal && gitControl(real) || linkDenied(real, home, lp) || linkDenied(resolved, home, lp) || linkDenied(p, home, lp)) {
			return fileFS{}, newVerbError(ErrVerbForbidden, peer+" cannot change the protected path "+echoName(tildePath(real, home))+". Choose a project folder.")
		}
		root := ""
		if personal {
			root = volumeRoot(real)
		} else {
			for _, r := range roots {
				if pathUnder(real, r) {
					root = r
					break
				}
			}
		}
		if root == "" {
			where := linkRootPaths(policy)
			if restricted {
				where = []string{home}
			}
			return fileFS{}, newVerbError(ErrVerbForbidden, peer+" cannot write "+echoName(tildePath(real, home))+". "+linkRootsMessage(home, where))
		}
		if drop, err := rd.dropRoot(d); err == nil && pathUnder(real, rd.dir(drop)) {
			if rel, err := filepath.Rel(rd.dir(drop), real); err != nil || !strings.Contains(rel, string(filepath.Separator)) {
				LogBasic("Link %s (peer %q) refused a file write to %s: the top of the drop folder", cs.clientID, peer, p)
				return fileFS{}, verbErrDetail(ErrVerbForbidden, peer+" cannot write "+echoName(tildePath(real, home))+". In the drop folder, files go only into a drop that file-drop-dir makes.", "Nothing was written.")
			}
		}
		if chosen != "" && chosen != root {
			return fileFS{}, newVerbError(ErrVerbCrossDevice, "the paths are in two folders that a link writes apart, so tuios does not move between them")
		}
		chosen = root
	}
	if chosen == "" {
		return fileFS{}, nil
	}
	r, err := openRealDir(chosen, true)
	if err != nil {
		return fileFS{}, fileError("open", chosen, err)
	}
	denied := func(path string, change bool) bool {
		keys := linkDenyKeys(path, home, lp)
		if confirmed != "" {
			return path != confirmed && (change || path != filepath.Dir(confirmed))
		}
		return hidden(path) || personal && gitControl(path) || keys.covers(path) || change && keys.holds(path)
	}
	return fileFS{root: r, dir: chosen, link: true, rd: rd, denied: denied, held: &heldDir{}}, nil
}

func openRealDir(dir string, create bool) (*os.Root, error) {
	r, err := os.OpenRoot(dir)
	if parent := filepath.Dir(dir); create && parent != dir && errors.Is(err, fs.ErrNotExist) {
		up, err := openRealDir(parent, true)
		if err != nil {
			return nil, err
		}
		defer func() { _ = up.Close() }()
		if err := pathroot.MkdirAll(up, filepath.Base(dir), 0o755); err != nil {
			return nil, err
		}
		made, _, err := pathroot.OpenParent(up, filepath.Join(filepath.Base(dir), "_"))
		return made, err
	}
	if err != nil {
		return nil, err
	}
	if !openedIs(r, dir) {
		_ = r.Close()
		return nil, &fs.PathError{Op: "open", Path: dir, Err: pathroot.ErrLink}
	}
	return r, nil
}

func openedIs(r *os.Root, dir string) bool {
	f, err := r.Open(".")
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	if real, ok := fdPath(f); ok {
		real = trimDataVolume(real)
		return pathUnder(real, dir) && pathUnder(dir, real)
	}
	fi, err := f.Stat()
	li, lerr := os.Lstat(dir)
	return err == nil && lerr == nil && os.SameFile(fi, li) && realPath(dir) == dir
}

func (d *Daemon) receiveFolder(cs *connState) (string, *verbError) {
	policy := config.DefaultLinkPolicy()
	linked := cs != nil && cs.viaLink
	if linked {
		policy = d.linkPolicy(cs)
	}
	roots := linkRootPaths(policy)
	if len(roots) == 0 {
		return "", newVerbError(ErrVerbForbidden, "This machine accepts only drops. Drop the file on a pane.")
	}
	if !homeFiles(policy) {
		return roots[0], nil
	}
	dir := filepath.Dir(config.DefaultFilesRoot())
	if linked {
		fsys, verr := d.linkWriteFS(cs, filepath.Join(dir, "tuios-download"))
		if verr != nil {
			return "", verr
		}
		defer fsys.Close()
		if err := fsys.MkdirAll(fsys.confineDir(dir), 0o755); err != nil && !errors.Is(err, fs.ErrPermission) {
			return "", fileError("make the folder", dir, err)
		}
	} else if err := os.MkdirAll(dir, 0o700); err != nil && !errors.Is(err, fs.ErrPermission) {
		return "", fileError("make the folder", dir, err)
	}
	if runtime.GOOS == "darwin" && !canReceive(dir) {
		return filepath.Join(dir, "tuios"), nil
	}
	return dir, nil
}

func canReceive(dir string) bool {
	f, err := os.CreateTemp(dir, ".tuios-check-")
	if err != nil {
		return !errors.Is(err, fs.ErrPermission)
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return true
}

func linkRootsMessage(home string, roots []string) string {
	if len(roots) == 0 {
		return "Drop the file on a pane."
	}
	return "Choose " + echoName(tildePath(roots[0], home)) + " under this machine's files_roots."
}

func (f fileFS) confine(p string) string {
	if f.stage != nil && p == f.part {
		return p
	}
	if f.copyPath || f.root == nil {
		return p
	}
	real := f.rd.parent(p)
	if foldPaths && pathUnder(real, f.dir) && !strings.HasPrefix(real, f.dir) {
		real = f.dir + real[len(f.dir):]
	}
	return real
}

func (f fileFS) confineDir(p string) string {
	if f.copyPath || f.root == nil {
		return p
	}
	real := f.rd.dir(p)
	if foldPaths && pathUnder(real, f.dir) && !strings.HasPrefix(real, f.dir) {
		real = f.dir + real[len(f.dir):]
	}
	return real
}

func tildePath(p, home string) string {
	if home != "" && pathUnder(p, home) && len(p) >= len(home) {
		rest := strings.TrimPrefix(p[len(home):], string(filepath.Separator))
		if rest == "" {
			return "~"
		}
		return "~/" + filepath.ToSlash(rest)
	}
	return p
}
