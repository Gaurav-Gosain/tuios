package main

import (
	"errors"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/handover"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	takenHostBudget = 10 * time.Second
	takenHostEvery  = 250 * time.Millisecond
)

func runDaemonSessionOn(host, sessionName string, createNew bool) error {
	if host == "" || !handover.Holding() {
		return runSessionOn(host, sessionName, createNew, time.Time{})
	}
	return retryTakenHost(func(deadline time.Time) error {
		return runSessionOn(host, sessionName, createNew, deadline)
	}, handover.Holding)
}

func retryTakenHost(attach func(time.Time) error, holding func() bool) error {
	deadline := time.Now().Add(takenHostBudget)
	for {
		err := attach(deadline)
		if err == nil || !holding() || hostRefused(err) || time.Until(deadline) <= takenHostEvery {
			return err
		}
		time.Sleep(takenHostEvery)
		if time.Until(deadline) <= 0 {
			return err
		}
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
