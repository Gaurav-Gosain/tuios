package session

import (
	"os"
	"runtime"
)

var rexAttachSelf = func() string {
	if self, err := os.Executable(); err == nil && self != "" {
		return self
	}
	return "tuios"
}

func (d *Daemon) rexPaneDefault(opts *NewWindowOptions) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	target := d.manager.RexNewPane()
	if target == "" || len(opts.Command) > 0 || opts.Host != "" || opts.Popup || opts.Scratch ||
		opts.Rail != "" || opts.keepOpen || opts.direct != nil || opts.startsAgent {
		return false
	}
	if opts.Kind != "" && opts.Kind != "terminal" {
		return false
	}
	opts.Command = []string{rexAttachSelf(), "rex-attach", target}
	opts.closeOnExit = true
	return true
}
