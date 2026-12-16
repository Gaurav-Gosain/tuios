package config

import (
	"path/filepath"
	"slices"
	"strings"
)

// FilesRemoteConfig is the [files.remote] table: what a click on a path does
// when the path is on another machine. A path printed in a pane is on the
// machine where the pane's program runs, so a pane on a host, or a session
// this client reaches on a host, names files of that host.
//
// Every switch is on when it is absent. Enabled off turns all of it off, and
// a path of another machine is then plain text, as it was before.
type FilesRemoteConfig struct {
	// Enabled is the master switch for the files of other machines from a
	// click on a path.
	Enabled *bool `toml:"enabled"`
	// Preview lets ctrl+click on a path of another machine open the preview.
	Preview *bool `toml:"preview"`
	// Menu shows the rows for another machine (copy here, copy host:path) on
	// the path menu.
	Menu *bool `toml:"menu"`
	// OpenSystem lets "Open with the system app" copy a far file into the
	// private cache here and open it.
	OpenSystem *bool `toml:"open_system"`
	// CopyHere lets "Copy to this machine" start a copy of a far file.
	CopyHere *bool `toml:"copy_here"`
	// PreviewAskMB is the size in MiB above which a preview of a far file asks
	// first. 0 or absent is 10.
	PreviewAskMB int `toml:"preview_ask_mb"`
	// CacheMB is the most the cache of far copies holds, in MiB. The oldest
	// copies go first. 0 or absent is 4096.
	CacheMB int `toml:"cache_mb"`
	// AllowHosts names the hosts whose files a click may read. Empty allows
	// every host. A name may be a glob.
	AllowHosts []string `toml:"allow_hosts"`
	// DenyHosts names the hosts whose files a click never reads. It wins over
	// AllowHosts. A name may be a glob.
	DenyHosts []string `toml:"deny_hosts"`
	// OpenTypes lists the file extensions, such as ".pdf", that open with the
	// system app with no question. Any other type asks once in each run.
	OpenTypes []string `toml:"open_types"`
	// OpenPrograms lets the system app open a program or a script. Off, tuios
	// refuses a file with an execute bit or a program extension.
	OpenPrograms bool `toml:"open_programs"`
	// ReadOnly makes the copies that tuios opens here read-only, so that an
	// app does not save a change that never goes back to the far file.
	ReadOnly *bool `toml:"read_only"`
}

// The defaults of the [files.remote] limits.
const (
	DefaultRemotePreviewAskMB = 10
	DefaultRemoteCacheMB      = 4096
)

// RemoteUse names one use of a far file that a switch controls.
type RemoteUse int

// The uses of a far file, one per switch.
const (
	RemotePreview RemoteUse = iota
	RemoteMenu
	RemoteOpenSystem
	RemoteCopyHere
)

func onUnlessOff(b *bool) bool { return b == nil || *b }

// RemoteAllows reports whether a click may read the files of host for use.
func (c FilesConfig) RemoteAllows(host string, use RemoteUse) bool {
	r := c.Remote
	if !onUnlessOff(r.Enabled) || !r.HostAllowed(host) {
		return false
	}
	switch use {
	case RemotePreview:
		return onUnlessOff(r.Preview)
	case RemoteMenu:
		return onUnlessOff(r.Menu)
	case RemoteOpenSystem:
		return onUnlessOff(r.OpenSystem)
	case RemoteCopyHere:
		return onUnlessOff(r.CopyHere)
	}
	return false
}

// RemoteReadOnly reports whether a copy of a far file that tuios opens here
// is read-only.
func (c FilesConfig) RemoteReadOnly() bool { return onUnlessOff(c.Remote.ReadOnly) }

// HostAllowed reports whether the allow and deny lists let a click read the
// files of host.
func (r FilesRemoteConfig) HostAllowed(host string) bool {
	match := func(list []string) bool {
		return slices.ContainsFunc(list, func(p string) bool {
			ok, err := filepath.Match(strings.ToLower(strings.TrimSpace(p)), strings.ToLower(host))
			return err == nil && ok
		})
	}
	if match(r.DenyHosts) {
		return false
	}
	return len(r.AllowHosts) == 0 || match(r.AllowHosts)
}

// RemotePreviewAskBytes is the size above which a preview of a far file asks
// first.
func (c FilesConfig) RemotePreviewAskBytes() int64 {
	return mib(c.Remote.PreviewAskMB, DefaultRemotePreviewAskMB)
}

// RemoteCacheBytes is the most the cache of far copies holds.
func (c FilesConfig) RemoteCacheBytes() int64 {
	return mib(c.Remote.CacheMB, DefaultRemoteCacheMB)
}

// OpenTypeAllowed reports whether a file named name opens with the system app
// with no question.
func (r FilesRemoteConfig) OpenTypeAllowed(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext != "" && slices.ContainsFunc(r.OpenTypes, func(t string) bool {
		t = strings.ToLower(strings.TrimSpace(t))
		return t == ext || "."+t == ext
	})
}

var programExts = []string{
	".sh", ".bash", ".zsh", ".fish", ".command", ".tool", ".app", ".desktop",
	".exe", ".com", ".bat", ".cmd", ".ps1", ".psm1", ".vbs", ".vbe", ".js", ".jse",
	".wsf", ".wsh", ".msi", ".msp", ".scr", ".pif", ".lnk", ".jar", ".py", ".pyw",
	".pl", ".rb", ".php", ".run", ".bin", ".appimage", ".deb", ".rpm", ".pkg",
	".dmg", ".scpt", ".applescript", ".workflow", ".reg", ".hta", ".cpl",
	".mpkg", ".prefpane", ".saver", ".scptd",
}

// IsProgramName reports whether a desktop would run a file of this name as a
// program or a script.
func IsProgramName(name string) bool {
	return slices.Contains(programExts, strings.ToLower(filepath.Ext(name)))
}
