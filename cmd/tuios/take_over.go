package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/handover"
	"github.com/Gaurav-Gosain/tuios/internal/localclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const (
	takenHostBudget = 10 * time.Second
	takenHostEvery  = 250 * time.Millisecond
)

var takenNotice string

func runDaemonSessionOn(host, sessionName string, createNew bool) error {
	defer handover.GiveBack()
	began := time.Now()
	err := runSessionOn(host, sessionName, createNew)
	if host == "" || !handover.Holding() {
		return err
	}
	for err != nil && handover.Holding() && !hostRefused(err) && time.Since(began) < takenHostBudget {
		time.Sleep(takenHostEvery)
		err = runSessionOn(host, sessionName, createNew)
	}
	if err == nil || !handover.Holding() {
		return err
	}
	if back := app.WindowStateReturn(handover.Taken().App); back != "" {
		takenNotice = fmt.Sprintf("Session %s on %s did not open again. Open it from the sidebar. tuios was upgraded, and this window now shows %s on this machine.",
			sessionName, host, back)
		if lerr := runSessionOn("", back, false); !handover.Holding() {
			return lerr
		}
	}
	return &diagnosticError{
		What:  fmt.Sprintf("tuios was upgraded, and this window could not open session '%s' on %s again.", sessionName, host),
		Cause: shortCause(err),
		Fix:   fmt.Sprintf("run 'tuios attach --host %s %s'. The programs on %s keep running.", host, sessionName, host),
		Err:   err,
	}
}

func hostRefused(err error) bool {
	if session.AttachRefused(err) {
		return true
	}
	if connect, ok := errors.AsType[*session.HostConnectError](err); ok {
		switch connect.Code {
		case session.ErrVerbUnknownHost, session.ErrVerbProtocolMismatch, session.ErrVerbUnknownVerb:
			return true
		}
	}
	_, mismatch := errors.AsType[*session.ProtocolMismatchError](err)
	return mismatch
}

func passWindow(c *localclient.Client, last *app.OS) *handover.State {
	st := &handover.State{Version: session.HandoverVersion, App: last.WindowState()}
	if last.UpgradeExec.Seamless {
		st.Screen = c.HandOver()
	}
	if st.Screen != nil {
		last.Cleanup()
		return st
	}
	c.Close()
	c.Finish(last)
	terminal.ResetTerminal()
	return st
}

func shortCause(err error) string {
	diag, ok := errors.AsType[*diagnosticError](err)
	switch {
	case ok && diag.What != "":
		return diag.What
	case ok && diag.Err != nil:
		return diag.Err.Error()
	}
	return err.Error()
}
