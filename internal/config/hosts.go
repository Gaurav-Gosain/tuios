package config

// HostConfig is one [hosts.NAME] table.
type HostConfig struct {
	// Addr is anything ssh understands, ssh_config aliases included. A host
	// with no addr is ignored, and the daemon logs why.
	Addr string `toml:"addr"`
	// ConnectTimeout is how many seconds one dial may take before the host is
	// called unreachable. Zero uses the built-in default. It is also handed to
	// ssh, so a machine that is powered off is reported rather than waited on.
	ConnectTimeout int `toml:"connect_timeout,omitempty"`
	// Command is the tuios binary on the far side. Empty means the link finds
	// one itself: on the PATH, at the known install paths, or through the
	// login shell. Set it to run a given binary instead; nothing is then
	// looked for.
	Command string `toml:"command,omitempty"`
	// SSHOptions are extra arguments passed to ssh before the address, for a
	// host that needs a flag ssh_config cannot carry.
	SSHOptions []string `toml:"ssh_options,omitempty"`
	// ReposRoot is the directory on the host where its checkouts live. When
	// a command on this machine names a repository on the host by its origin
	// URL (fan --host, worktree new --host, start-agent -s HOST:SESSION), the
	// host looks for the checkout under it, and clones into it with --clone.
	// Empty lets the host look under its usual source directories. It is a
	// path on the host, written the way the host reads it: absolute, or
	// starting with ~/ for the host's home.
	ReposRoot string `toml:"repos_root,omitempty"`
	// TailscaleLogin is the origin of a Headscale server that sends this
	// host's Tailscale SSH check, such as "https://headscale.example". tuios
	// shows and opens a sign-in link only on Tailscale's own login origins
	// and on this one, because the banner that carries the link can be
	// printed by anything on the host.
	TailscaleLogin string `toml:"tailscale_login,omitempty"`
	// ForwardX11 shows X11 programs that run in a pane on the host on this
	// machine's display, like ssh -X. Off by default. The host must allow
	// x11 for this machine.
	ForwardX11 bool `toml:"forward_x11,omitempty"`
	// ForwardX11Trusted forwards with the person's own X cookie, like
	// ssh -Y, instead of an untrusted one.
	ForwardX11Trusted bool `toml:"forward_x11_trusted,omitempty"`
	// X11Display is the display to forward to. Empty uses DISPLAY of the
	// daemon on this machine.
	X11Display string `toml:"x11_display,omitempty"`
	// Transport is how the link reaches the host: "ssh", the default, or
	// "trp". A trp host needs a TRP server on the host and its pin, which
	// tuios connect keeps.
	Transport string `toml:"transport,omitempty"`
	// TRPAddr is the TRP server of the host, as host or host:port. Empty
	// takes the machine of addr and port 7878.
	TRPAddr string `toml:"trp_addr,omitempty"`

	// Allow is the capabilities the machine gets, from LinkCapabilities. Nil
	// inherits [hosts."*"] and then DefaultLinkAllow; an empty list allows
	// nothing.
	Allow []string `toml:"allow,omitzero"`
	// AllowWithKey is more capabilities, which only a connection that proves
	// the ssh key pinned to this name gets. Another machine that gives the
	// same name does not get them. A Yes to a paired machine writes here. It
	// has no meaning in [hosts."*"], because a key belongs to one name.
	AllowWithKey []string `toml:"allow_with_key,omitzero"`
	// HoldMail, when true, holds mail from the machine in the Inbox until the
	// person passes it on. Nil inherits.
	HoldMail *bool `toml:"hold_mail,omitempty"`
	// HostedGrace is how long a pane this machine runs for the other one
	// outlives a dropped link, waiting to be reattached, as a Go duration
	// such as "10m". "0" ends it with the link. Empty inherits.
	HostedGrace string `toml:"hosted_grace,omitempty"`
	// FilesRoots are the folders here that the machine may write files in
	// over the link, with the files capability: copies to this machine, new
	// folders, moves and removes. Each is absolute or starts with ~. Nil
	// inherits [hosts."*"] and then the receive folder (DefaultFilesRoot);
	// an empty list lets the machine write nowhere but the drop folder. The
	// deny list in internal/session applies inside every root.
	FilesRoots []string `toml:"files_roots,omitempty"`
	// FilesReadRoots are the folders here that the machine may read files
	// from over the link: file-read, file-hash, file-walk, a copy out, and
	// file-stat and file-list. Nil inherits [hosts."*"] and then no limit
	// beyond the read deny list in internal/session. A list holds reads to
	// those folders and the write roots. The read deny list applies inside
	// every root.
	FilesReadRoots []string `toml:"files_read_roots,omitempty"`
	// FilesMinFree is the free space a write over the link must leave on the
	// disk it lands on, such as "2GiB" or "500MB". Empty inherits
	// [hosts."*"] and then DefaultFilesMinFree.
	FilesMinFree string `toml:"files_min_free,omitempty"`
	// FilesMaxEntries is how many new files and folders the machine may
	// make here in ten minutes, over the link. Nil inherits [hosts."*"] and
	// then DefaultFilesMaxEntries; 0 turns the bound off.
	FilesMaxEntries *int64 `toml:"files_max_entries,omitempty"`
	// Pair is the id tuios pair wrote for the device of this name. The key it
	// pinned sends the same id, and the daemon refuses a pinned key whose id
	// is not this one, so a table written later under the same name does not
	// open the link for an old key.
	Pair string `toml:"pair,omitempty"`
}

// HasLinkPolicy reports whether the entry says anything about what the
// machine of its name may do here.
func (h HostConfig) HasLinkPolicy() bool {
	return h.Allow != nil || h.AllowWithKey != nil || h.HoldMail != nil || h.HostedGrace != "" || h.FilesRoots != nil ||
		h.FilesReadRoots != nil || h.FilesMinFree != "" || h.FilesMaxEntries != nil
}
