package config

import "time"

// ShellConfig is the [shell] table: what tuios does to the shells it starts
// in panes. The daemon reads it when it spawns a pane, so a change applies to
// the next pane.
type ShellConfig struct {
	// Integration is whether tuios turns on OSC 133 prompt marks in the bash
	// and zsh shells it starts: auto (the default) or off. tuios edits no
	// file of yours: it starts the shell so that it reads your startup files
	// and then the marks. See internal/shellinteg.
	Integration string `toml:"integration"`
	// Login starts the shell of each new pane as a login shell, as a
	// terminal does on macOS, so it reads the login files (.zprofile,
	// .bash_profile, .profile). Off by default. See shellinteg.Login.
	Login bool `toml:"login"`
	// WarmShells is how many shells tuios starts ahead of time, so a new
	// pane opens on a prompt that is already drawn. The default is 1. 0
	// turns it off. See internal/session/warm_pool.go.
	WarmShells *int `toml:"warm_shells"`
	// SlowCommandSeconds is how long a shell command runs before tuios tells
	// the person that it ended: a toast in attached clients, an Inbox item,
	// and a phone notice when notify.triggers.command is on. The default is
	// 15. 0 turns it off. See internal/session/slow_commands.go.
	SlowCommandSeconds *int `toml:"slow_command_seconds"`
}

// DefaultSlowCommandSeconds is the [shell] slow_command_seconds default.
const DefaultSlowCommandSeconds = 15

// SlowCommandAfter is slow_command_seconds as a duration, with the default
// for unset and 0 (off) for a negative value.
func (c ShellConfig) SlowCommandAfter() time.Duration {
	if c.SlowCommandSeconds == nil {
		return DefaultSlowCommandSeconds * time.Second
	}
	return time.Duration(max(0, *c.SlowCommandSeconds)) * time.Second
}

// DefaultWarmShells is the [shell] warm_shells default.
const DefaultWarmShells = 1

// WarmShellCount is warm_shells, with the default for unset and 0 for a
// negative value.
func (c ShellConfig) WarmShellCount() int {
	if c.WarmShells == nil {
		return DefaultWarmShells
	}
	return max(0, *c.WarmShells)
}

const (
	// ShellIntegrationAuto turns the marks on for a shell tuios knows how to
	// set up, and leaves any other shell alone.
	ShellIntegrationAuto = "auto"
	// ShellIntegrationOff starts every shell as it is.
	ShellIntegrationOff = "off"
)

// ShellIntegrationModes are the accepted shell.integration values.
var ShellIntegrationModes = []string{ShellIntegrationAuto, ShellIntegrationOff}

// ShellIntegrationOn reports whether mode turns the marks on. Empty, and any
// value that is not off, is auto: validation warns about a typo, and the
// default is the safe reading of one.
func ShellIntegrationOn(mode string) bool {
	return mode != ShellIntegrationOff
}
