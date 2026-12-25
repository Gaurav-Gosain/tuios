package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// Link capabilities, the values of allow.
const (
	// LinkAllowList reads: listings, captures, screenshots, agent state, the
	// Inbox, prompt peeks, waits and the event stream.
	LinkAllowList = "list"
	// LinkAllowMail sends and reads agent mail and uses the stash.
	LinkAllowMail = "mail"
	// LinkAllowOpen starts processes here: sessions, windows, panes run for
	// the other machine, worktrees and fans.
	LinkAllowOpen = "open"
	// LinkAllowPreview connects to the servers that programs in panes here
	// run on the loopback, to show their pages. It starts nothing and
	// reaches no port of another program. open includes it, and reaches any
	// port of the loopback.
	LinkAllowPreview = "preview"
	// LinkAllowWrite changes what is already here: typing into panes, closing
	// and moving windows, options, layouts, names and agent reports.
	LinkAllowWrite = "write"
	// LinkAllowRespond answers what waits for the person: prompts, held
	// approvals, and dismissing Inbox items.
	LinkAllowRespond = "respond"
	// LinkAllowFiles reads and writes files here with the file verbs: a
	// file's bytes, copies in and out, new folders, moves and removes. It is
	// apart from write, so a person can stop file writes from a machine and
	// still let it type into panes. A write that arrives over a link lands
	// only in the folders of files_roots (the receive folder unless the
	// person adds more), and never in the folders that hold keys, shell
	// start files and tuios's own config. A read never returns keys or
	// credentials. See verb_files_confine.go in internal/session.
	LinkAllowFiles = "files"
	// LinkAllowTranscripts reads an agent's conversation (agent-transcript)
	// for the person at a client attached over the link. It is apart from
	// respond, which also answers prompts and approvals for the person, so a
	// machine can show the conversation without answering anything. The
	// daemon still needs the attach nonce of a person's client that came
	// over the link-human socket: an agent in a pane, a link the hub did not
	// vouch for, and a caller with no nonce stay refused. respond includes
	// it, so a table written before it existed keeps what it had.
	LinkAllowTranscripts = "transcripts"
	// LinkAllowX11 lets the machine show programs that run in its panes
	// here on its own display, when it asks with forward_x11. Each X client
	// then reaches the display of that machine.
	LinkAllowX11 = "x11"
)

// LinkCapabilities is every capability, in the order they are documented.
var LinkCapabilities = []string{LinkAllowList, LinkAllowMail, LinkAllowOpen, LinkAllowPreview, LinkAllowWrite, LinkAllowRespond, LinkAllowFiles, LinkAllowTranscripts, LinkAllowX11}

// LinkRelayCapabilities is what a machine needs to relay through this one to
// its hosts: every capability there was before files. A table written for
// v0.9 that allows all five keeps relaying. The transfer verbs, which relay
// file bytes, need files as well.
var LinkRelayCapabilities = []string{LinkAllowList, LinkAllowMail, LinkAllowOpen, LinkAllowWrite, LinkAllowRespond}

// LinkCapabilityWords says what a capability lets a machine do, for a
// refusal a person reads.
func LinkCapabilityWords(c string) string {
	switch c {
	case LinkAllowList:
		return "read listings and screens"
	case LinkAllowMail:
		return "send and read agent mail"
	case LinkAllowOpen:
		return "start programs"
	case LinkAllowPreview:
		return "open the web pages of panes"
	case LinkAllowWrite:
		return "type into panes and change windows"
	case LinkAllowRespond:
		return "answer for the person"
	case LinkAllowFiles:
		return "read and write files"
	case LinkAllowTranscripts:
		return "read agent conversations"
	case LinkAllowX11:
		return "show programs on its own display"
	}
	return c
}

// DefaultLinkAllow is what a machine may do here when nothing says otherwise.
// It is what every link could do before the policy existed, less respond:
// answering a prompt for the person is opt-in. files is on: a machine that
// may type into a shell here can already move files, and the file verbs keep
// its writes to the receive folder unless files_roots says more.
// transcripts is on: the person's own client attached over the link reads
// the conversation of an agent there, as it does on this machine.
// x11 is on: forwarding starts only when the other machine asks for it with
// forward_x11, as ssh -X does with a server that allows it.
var DefaultLinkAllow = []string{LinkAllowList, LinkAllowMail, LinkAllowOpen, LinkAllowWrite, LinkAllowFiles, LinkAllowTranscripts, LinkAllowX11}

// DefaultHostedGrace is how long a pane run here for another machine outlives
// a dropped link when nothing says otherwise.
const DefaultHostedGrace = 10 * time.Minute

// MaxHostedGrace bounds hosted_grace, so a typo of hours cannot leave a
// process nobody can reach running for a week.
const MaxHostedGrace = 24 * time.Hour

const allowWithKey = "allow_with_key"

// LinkPolicyDefaultName is the [hosts] key whose policy applies to every
// machine without a table of its own.
const LinkPolicyDefaultName = "*"

// LinkPolicy is what one machine may do here, resolved.
type LinkPolicy struct {
	// Peer is the name the machine arrived under, empty when it gave none.
	Peer string
	// Allow is the capabilities it has, a subset of LinkCapabilities.
	Allow []string
	// AllowWithKey is what it also has on a connection that proved the key
	// pinned to its name. Allows does not count it: see WithKey.
	AllowWithKey []string
	// HoldMail holds its mail in the Inbox until the person passes it on.
	HoldMail bool
	// HostedGrace is how long a pane run for it outlives a dropped link.
	HostedGrace time.Duration
	// FilesRoots are the folders files_roots names, as written: absolute or
	// starting with ~. Nil is the receive folder, DefaultFilesRoot. Empty is
	// no folder at all.
	FilesRoots []string
	// FilesReadRoots are the folders files_read_roots names, as written. Nil
	// is no limit beyond the read deny list.
	FilesReadRoots []string
	// FilesMinFree is the free space in bytes a write over the link must
	// leave on its disk.
	FilesMinFree int64
	// FilesMaxEntries is how many new files and folders the machine may make
	// here in FilesEntryWindow. 0 is no bound.
	FilesMaxEntries int64
	// Source names the table the policy came from, for an error that tells
	// the caller which key to change: hosts.laptop, hosts."*", or empty for
	// the built-in default.
	Source string
	// AllowSource is the table the allow list came from, written as in the
	// config: [hosts.laptop] or [hosts."*"]. Empty for the built-in default.
	AllowSource string
}

// Allows reports whether the policy grants every capability in caps.
// respond includes transcripts, and open includes preview.
func (p LinkPolicy) Allows(caps ...string) bool {
	in := map[string]string{LinkAllowTranscripts: LinkAllowRespond, LinkAllowPreview: LinkAllowOpen}
	for _, c := range caps {
		if !slices.Contains(p.Allow, c) && (in[c] == "" || !slices.Contains(p.Allow, in[c])) {
			return false
		}
	}
	return true
}

// WithKey is the policy of a connection that proved the key pinned to the
// name: it allows AllowWithKey too.
func (p LinkPolicy) WithKey() LinkPolicy {
	if len(p.AllowWithKey) > 0 {
		p.Allow = cleanLinkAllow(slices.Concat(p.Allow, p.AllowWithKey))
	}
	return p
}

// DefaultLinkPolicy is the policy with nothing configured.
func DefaultLinkPolicy() LinkPolicy {
	return LinkPolicy{Allow: slices.Clone(DefaultLinkAllow), HostedGrace: DefaultHostedGrace, FilesMinFree: DefaultFilesMinFree, FilesMaxEntries: DefaultFilesMaxEntries}
}

// DefaultFilesMaxEntries is how many new files and folders a machine may make
// here over a link in FilesEntryWindow when files_max_entries says nothing.
// files_min_free bounds bytes, and an empty file costs none, so without this
// a machine could use up the disk's inodes while the byte reserve holds. A
// folder copy of this many files lands at full speed; past it, the copy goes
// on at the rate the window gives back.
const DefaultFilesMaxEntries = 20000

// FilesEntryWindow is the time files_max_entries counts over. The count goes
// down evenly across it, so a machine that made the most it may makes more
// again at files_max_entries per window.
const FilesEntryWindow = 10 * time.Minute

// DefaultFilesMinFree is the free space a write over a link leaves on its
// disk when files_min_free says nothing: 1 GiB.
const DefaultFilesMinFree = 1 << 30

// ParseFilesMinFree reads files_min_free: a whole number of bytes with an
// optional unit, B, KB, MB, GB, TB (powers of 1000) or KiB, MiB, GiB, TiB
// (powers of 1024). "0" turns the reserve off.
func ParseFilesMinFree(s string) (int64, error) {
	s = strings.TrimSpace(s)
	units := []struct {
		suffix string
		mul    int64
	}{
		{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"GiB", 1 << 30}, {"TiB", 1 << 40},
		{"KB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12}, {"B", 1},
	}
	mul := int64(1)
	num := s
	for _, u := range units {
		if n, ok := strings.CutSuffix(s, u.suffix); ok {
			num, mul = strings.TrimSpace(n), u.mul
			break
		}
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil || n < 0 || n > (1<<62)/mul {
		return 0, errfmt.Errorf("%q is not a size such as \"2GiB\" or \"500MB\"", s)
	}
	return n * mul, nil
}

// LinkPolicyFor resolves the policy for a machine that linked in as peer:
// the built-in default, then [hosts."*"], then [hosts.PEER]. A field an entry
// leaves unset is inherited from the one before it. Unknown capabilities and
// an unreadable hosted_grace are ignored here; ValidateConfig reports them.
func LinkPolicyFor(hosts map[string]HostConfig, peer string) LinkPolicy {
	p := DefaultLinkPolicy()
	p.Peer = peer
	apply := func(key string, h HostConfig) {
		if !h.HasLinkPolicy() {
			return
		}
		if h.Allow != nil {
			p.Allow = cleanLinkAllow(h.Allow)
			p.AllowSource = "[hosts." + key + "]"
		}
		if key != `"*"` {
			p.AllowWithKey = cleanLinkAllow(h.AllowWithKey)
		}
		if h.HoldMail != nil {
			p.HoldMail = *h.HoldMail
		}
		if h.HostedGrace != "" {
			if d, err := ParseHostedGrace(h.HostedGrace); err == nil {
				p.HostedGrace = d
			}
		}
		if h.FilesRoots != nil {
			p.FilesRoots = cleanFilesRoots(h.FilesRoots)
		}
		if h.FilesReadRoots != nil {
			p.FilesReadRoots = cleanFilesRoots(h.FilesReadRoots)
		}
		if h.FilesMinFree != "" {
			if n, err := ParseFilesMinFree(h.FilesMinFree); err == nil {
				p.FilesMinFree = n
			}
		}
		if h.FilesMaxEntries != nil && *h.FilesMaxEntries >= 0 {
			p.FilesMaxEntries = *h.FilesMaxEntries
		}
		p.Source = "hosts." + key
	}
	if h, ok := hosts[LinkPolicyDefaultName]; ok {
		apply(`"*"`, h)
	}
	if peer != "" && peer != LinkPolicyDefaultName {
		if h, ok := hosts[peer]; ok {
			apply(peer, h)
		} else {
			for key, h := range hosts {
				if strings.EqualFold(key, peer) {
					apply(key, h)
					break
				}
			}
		}
	}
	return p
}

func cleanLinkAllow(in []string) []string {
	out := make([]string, 0, len(in))
	for _, c := range LinkCapabilities {
		found := false
		for _, s := range in {
			if strings.TrimSpace(s) == c {
				found = true
				break
			}
		}
		if found {
			out = append(out, c)
		}
	}
	return out
}

func cleanFilesRoots(in []string) []string {
	out := make([]string, 0, len(in))
	for _, r := range in {
		r = strings.TrimSpace(r)
		if !validFilesRoot(r) {
			continue
		}
		if r != "~" && !strings.HasPrefix(r, "~/") {
			r = filepath.Clean(r)
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

func validFilesRoot(r string) bool {
	return r == "~" || strings.HasPrefix(r, "~/") || filepath.IsAbs(r)
}

// DefaultFilesRoot is the receive folder: where another machine may write
// files here when files_roots says nothing. It is a tuios folder in the
// downloads folder: ~/Downloads/tuios on macOS and Windows, and on other
// systems the XDG download folder ($XDG_DOWNLOAD_DIR, or the one
// user-dirs.dirs names) or ~/Downloads. It is empty when there is no home
// folder.
func DefaultFilesRoot() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	dl := filepath.Join(home, "Downloads")
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		if d := xdgDownloadDir(home); d != "" {
			dl = d
		}
	}
	return filepath.Join(dl, "tuios")
}

func xdgDownloadDir(home string) string {
	expand := func(v string) string {
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if strings.HasPrefix(v, "$HOME") {
			v = home + v[len("$HOME"):]
		}
		if !filepath.IsAbs(v) {
			return ""
		}
		return filepath.Clean(v)
	}
	if v := os.Getenv("XDG_DOWNLOAD_DIR"); v != "" {
		return expand(v)
	}
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	data, err := os.ReadFile(filepath.Join(cfg, "user-dirs.dirs"))
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_DOWNLOAD_DIR="); ok {
			return expand(v)
		}
	}
	return ""
}

// ParseHostedGrace reads hosted_grace: a Go duration, or "0" for none. A
// negative value is an error and a value past MaxHostedGrace is cut to it.
func ParseHostedGrace(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, errfmt.Errorf("%q is not a duration such as \"10m\" or \"0\"", s)
	}
	if d < 0 {
		return 0, errfmt.Errorf("%q is negative", s)
	}
	return min(d, MaxHostedGrace), nil
}

func validateLinkPolicies(cfg *UserConfig, result *ValidationResult) {
	for name, h := range cfg.Hosts {
		for i, c := range slices.Concat(h.Allow, h.AllowWithKey) {
			if !slices.Contains(LinkCapabilities, strings.TrimSpace(c)) {
				key := "allow"
				if i >= len(h.Allow) {
					key = allowWithKey
				}
				result.Warnings = append(result.Warnings, ValidationError{
					Field:   "hosts." + name,
					Key:     key,
					Message: fmt.Sprintf("'%s' is not a capability (allowed: %s); it is ignored", c, strings.Join(LinkCapabilities, ", ")),
				})
			}
		}
		if name == LinkPolicyDefaultName && h.AllowWithKey != nil {
			result.Warnings = append(result.Warnings, ValidationError{
				Field:   "hosts." + name,
				Key:     allowWithKey,
				Message: "a key belongs to one machine. tuios ignores this. Put it in the table of that machine",
			})
		}
		for _, r := range h.FilesRoots {
			if !validFilesRoot(strings.TrimSpace(r)) {
				result.Warnings = append(result.Warnings, ValidationError{
					Field:   "hosts." + name,
					Key:     "files_roots",
					Message: fmt.Sprintf("'%s' is not an absolute path or a path that starts with ~. tuios ignores it", r),
				})
			}
		}
		for _, r := range h.FilesReadRoots {
			if !validFilesRoot(strings.TrimSpace(r)) {
				result.Warnings = append(result.Warnings, ValidationError{
					Field:   "hosts." + name,
					Key:     "files_read_roots",
					Message: fmt.Sprintf("'%s' is not an absolute path or a path that starts with ~. tuios ignores it", r),
				})
			}
		}
		if h.FilesMinFree != "" {
			if _, err := ParseFilesMinFree(h.FilesMinFree); err != nil {
				result.Warnings = append(result.Warnings, ValidationError{
					Field:   "hosts." + name,
					Key:     "files_min_free",
					Message: err.Error() + ". tuios uses the inherited value",
				})
			}
		}
		if h.FilesMaxEntries != nil && *h.FilesMaxEntries < 0 {
			result.Warnings = append(result.Warnings, ValidationError{
				Field:   "hosts." + name,
				Key:     "files_max_entries",
				Message: "files_max_entries is 0 or more. tuios uses the inherited value",
			})
		}
		if h.HostedGrace != "" {
			if _, err := ParseHostedGrace(h.HostedGrace); err != nil {
				result.Warnings = append(result.Warnings, ValidationError{
					Field:   "hosts." + name,
					Key:     "hosted_grace",
					Message: err.Error() + ". tuios uses the inherited value",
				})
			}
		}
	}
}
