package app

import (
	"encoding/json"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) itemMachine(host string) string {
	if host == "" {
		return m.attachedMachine()
	}
	return host
}

//go:noinline
func (m *OS) machineDialer(machine string) inboxDial {
	build := ""
	if m.DaemonClient != nil {
		build = m.DaemonClient.ClientVersion()
	}
	return func() (*session.VerbClient, error) { return dialMachine(machine, build) }
}

func (m *OS) attachedDialer() inboxDial { return m.machineDialer(m.attachedMachine()) }

func (m *OS) machineCaller(machine string) inboxVerbCall {
	if m.Inbox.call != nil {
		return m.Inbox.call
	}
	dial := m.machineDialer(machine)
	return func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		client, err := dial()
		if err != nil {
			return nil, err
		}
		defer func() { _ = client.Close() }()
		return client.CallWithTimeout(verb, params, timeout)
	}
}

func dialMachine(machine, build string) (*session.VerbClient, error) {
	if machine == "" || machine == federation.LocalHostName {
		return dialVerbLocal(build)
	}
	c, _, err := dialVerbThroughHost(machine, build)
	return c, err
}

var (
	dialVerbThroughHost = session.DialVerbClientThroughHost
	dialVerbLocal       = session.DialVerbClientAs
)
