package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func (d *Daemon) verbDaemonUpgrade(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Binary string `json:"binary"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if cs != nil && cs.viaLink {
		return nil, verbErrDetail(ErrVerbForbidden, "daemon-upgrade is refused over a link", "Nothing was changed. Run tuios daemon upgrade on the machine whose daemon it is.")
	}
	notConfirmed := func(code, why string) *verbError {
		return verbErrDetail(code, "daemon-upgrade is for the person, and an upgrade asked for from a pane needs their Yes in a dialog at an attached client. Nothing was changed. "+why+".", "The dialog opens on every attached client and shows the binary, its version and the pane that asked. From a terminal outside tuios, tuios daemon upgrade needs no dialog.")
	}
	notPerson := func(why string) *verbError { return notConfirmed(ErrVerbForbidden, why) }
	confirm := !d.mayActAsHuman(cs) || d.mayBePane(cs)
	if confirm && d.callerIsPlugin(cs) {
		return nil, verbErrDetail(ErrVerbForbidden, "daemon-upgrade is for the person. A plugin cannot upgrade the daemon, and no dialog is shown for one. Nothing was changed. Run tuios daemon upgrade from a terminal outside tuios", "From a pane, the upgrade asks the person in a dialog at an attached client instead.")
	}
	if p.Binary == "" || !filepath.IsAbs(p.Binary) {
		return nil, invalidParam("binary", "binary must be the absolute path of a tuios binary")
	}
	if d.handoffArgs == nil {
		return nil, upgradeRefusal(d.handoffRefusal())
	}
	req := handoffRequest{binary: p.Binary}
	if confirm {
		pin, err := statFileID(p.Binary)
		if err != nil {
			return nil, upgradeRefusal(errfmt.Errorf("%s: %w", p.Binary, err))
		}
		if why := d.upgradeDialogRefusal(); why != "" {
			LogBasic("Live upgrade from a pane refused: %s", why)
			return nil, notPerson(why)
		}
		bin, err := preflightBinary(p.Binary, preflightOpts{copy: req.copyRoute})
		if err != nil {
			return nil, upgradeRefusal(err)
		}
		bin.close()
		if bin.file != pin {
			return nil, upgradeRefusal(errfmt.Errorf("%s was replaced while it was being checked. Run the upgrade again when the install has finished", bin.path))
		}
		shown := exitedRemoteLabels(d.manager.AllSessions())
		if code, why := d.confirmUpgrade(cs, bin, shown); why != "" {
			return nil, notConfirmed(code, why)
		}
		req.binary, req.pinned = bin.path, &bin.file
		req.shownExited = append([]string{}, shown...)
	}
	clients := d.tuiClientCount()
	run, err := d.prepareHandoff(req)
	if err != nil {
		return nil, upgradeRefusal(err)
	}
	cs.takeover = func(*bufio.Reader) { LogError("Live upgrade: %v", run.commit()) }
	cs.abandon = run.callerLeft
	return map[string]any{
		"type":           "daemon_upgrading",
		"pid":            os.Getpid(),
		"instance":       d.instance,
		"from":           d.version,
		"to":             run.bin.accepts.Version,
		"binary":         run.bin.path,
		"handoff":        HandoffVersion,
		"panes":          run.panes,
		"manifest_bytes": run.manifestBytes,
		"clients":        clients,
		"preflight_ms":   int64(run.stats.PreflightMS),
		"closed_remote":  run.closedRemote,
	}, nil
}

func upgradeRefusal(err error) *verbError {
	if errors.Is(err, syscall.ENOSPC) {
		return newVerbError(ErrVerbDiskFull, "The disk is full. The daemon is still running. Free disk space and retry the upgrade")
	}
	code := ErrVerbUpgradeRefused
	if errors.Is(err, errHandoffBusy) {
		code = ErrVerbBusy
	}
	return verbErrDetail(code, err.Error(), "Nothing was changed. Every pane and client is as it was. "+restartAdvice())
}
