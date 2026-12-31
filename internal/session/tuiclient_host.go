package session

import (
	"errors"
	"fmt"

	"github.com/Gaurav-Gosain/tuios/internal/tape"
)

// ConnectThroughHost connects to the daemon on host by way of the daemon on
// this machine, and performs the handshake with it.
//
// The local daemon opens a stream on its link to the host and relays; see
// open-host-connection. From the handshake on, the client is an ordinary
// client of the remote daemon, and its errors say which machine they are
// about.
func (c *TUIClient) ConnectThroughHost(host, version string, width, height int, caps *ClientCapabilities) (HostConnectionInfo, error) {
	conn, err := dialHub()
	if err != nil {
		return HostConnectionInfo{}, err
	}
	c.conn = conn
	c.br = nil

	agent := c.SSHAuthSock
	if remoteDaemon.Load() != nil {
		agent = ""
	}
	info, err := openHostConnectionParams(conn, c.reader(), host, hostConnectionParams(host, agent, true))
	if err != nil {
		_ = conn.Close()
		return HostConnectionInfo{}, err
	}
	c.viaHost = host
	if c.OnHostLinked != nil {
		c.OnHostLinked()
	}
	if err := c.handshake(version, width, height, caps); err != nil {
		_ = conn.Close()
		return info, &HostHandshakeError{Host: host, Info: info, Err: err}
	}
	return info, nil
}

// DaemonElsewhere reports whether the daemon this client is attached to runs on
// another machine: through a host link, or over TRP with tuios connect. A path
// that a pane of such a daemon names is a path on that machine.
func (c *TUIClient) DaemonElsewhere() bool { return c.viaHost != "" }

// HostHandshakeError reports a host whose daemon answered the connection and
// then refused the binary handshake, or could not be understood. It is the
// version skew case for an attach: the link is up, the control protocol
// matched, and the attach protocol did not. The message names the machine.
type HostHandshakeError struct {
	Command bool
	Host    string
	Info    HostConnectionInfo
	Err     error
}

func (e *HostHandshakeError) Error() string {
	if _, ok := errors.AsType[*ProtocolMismatchError](e.Err); ok {
		return fmt.Sprintf("tuios on %s speaks a different attach protocol. Upgrade tuios on %s or on this machine. %v",
			e.Host, e.Host, e.Err)
	}
	if isConnectionGone(e.Err) {
		if e.Command {
			return "The link to " + e.Host + " closed before Tuios could send the command. Try again after it reconnects."
		}
		return fmt.Sprintf("tuios on %s closed the connection before it answered. Its daemon may have stopped. Run 'tuios hosts' to see the link.", e.Host)
	}
	return fmt.Sprintf("tuios on %s did not accept this client. %v", e.Host, e.Err)
}

// Refusal returns the reason for a permanent refusal of the greeting.
// A zero code leaves a host reconnect free to retry.
func (e *HostHandshakeError) Refusal() (int, string) {
	if refusal, ok := errors.AsType[*helloRefused](e.Err); ok {
		switch refusal.code {
		case ErrCodeInvalidMessage, ErrCodeForbidden:
			return refusal.code, refusal.msg
		}
	}
	return 0, ""
}

func (e *HostHandshakeError) Unwrap() error { return e.Err }

// AskJumpCommand is what a switch_session from another machine becomes in
// this client: the client asks the person and goes there only after a yes. A
// daemon that sends fewer than switchArgCount arguments does not know the
// answer asked. It would wait for the switch and so learn the person's answer,
// so the client refuses it.
const AskJumpCommand = "ask_jump"

func (c *TUIClient) askHostSwitch(p *RemoteCommandPayload) {
	if c.viaHost != "" && p.CommandType == "switch_session" && len(p.TapeArgs) >= switchArgCount {
		p.CommandType = AskJumpCommand
	}
}

func (c *TUIClient) refuseHostCommand(p *RemoteCommandPayload) string {
	if c.viaHost == "" {
		return ""
	}
	if hostCommandAllowed(p) {
		return ""
	}
	if p.CommandType == "switch_session" {
		return fmt.Sprintf("refused: tuios on %s is too old to ask before a switch. Update tuios on %s and restart its daemon", c.viaHost, c.viaHost)
	}
	what := p.CommandType
	if p.CommandType == "tape_command" {
		what = p.TapeCommand
	}
	return fmt.Sprintf("refused: %s came from host %s and would change this machine, not the session", what, c.viaHost)
}

func hostCommandAllowed(p *RemoteCommandPayload) bool {
	switch p.CommandType {
	case "send_keys":
		return true
	case "list_dock_components", "list_hooks", "refresh_dock", "notice", AskJumpCommand:
		return true
	case "tape_command":
		return hostTapeCommandAllowed(tape.CommandType(p.TapeCommand))
	}
	return false
}

func hostTapeCommandAllowed(t tape.CommandType) bool {
	switch t {
	case tape.CommandTypeType, tape.CommandTypeSleep, tape.CommandTypeEnter, tape.CommandTypeSpace,
		tape.CommandTypeBackspace, tape.CommandTypeDelete, tape.CommandTypeTab, tape.CommandTypeEscape,
		tape.CommandTypeUp, tape.CommandTypeDown, tape.CommandTypeLeft, tape.CommandTypeRight,
		tape.CommandTypeHome, tape.CommandTypeEnd, tape.CommandTypeKeyCombo,
		tape.CommandTypeTerminalMode, tape.CommandTypeWindowManagementMode,
		tape.CommandTypeNewWindow, tape.CommandTypeCloseWindow, tape.CommandTypeNextWindow,
		tape.CommandTypePrevWindow, tape.CommandTypeFocusWindow, tape.CommandTypeRenameWindow,
		tape.CommandTypeMinimizeWindow, tape.CommandTypeRestoreWindow,
		tape.CommandTypeToggleTiling, tape.CommandTypeEnableTiling, tape.CommandTypeDisableTiling,
		tape.CommandTypeSnapLeft, tape.CommandTypeSnapRight, tape.CommandTypeSnapFullscreen,
		tape.CommandTypeSwitchWS, tape.CommandTypeMoveToWS, tape.CommandTypeMoveAndFollowWS,
		tape.CommandTypeSplit, tape.CommandTypeFocus, tape.CommandTypeRotateSplit,
		tape.CommandTypeEqualizeSplits, tape.CommandTypePreselect,
		tape.CommandTypeArrangePanes, tape.CommandTypeSetMultifocus,
		tape.CommandTypeWait, tape.CommandTypeWaitUntilRegex,
		tape.CommandTypeShowNotification, tape.CommandTypeFocusDirection, tape.CommandTypeToggleZoom,
		tape.CommandTypeSetMasterPosition, tape.CommandTypeSetMasterCount, tape.CommandTypeCycleMasterPosition,
		tape.CommandTypeAddMaster, tape.CommandTypeRemoveMaster, tape.CommandTypeSwapWithMaster,
		tape.CommandTypeFocusMaster,
		tape.CommandTypeSmartSplit, tape.CommandTypeCommandPalette, tape.CommandTypeComment:
		return true
	case "ListWindows", "GetSessionInfo", "GetWindow":
		return true
	}
	return false
}
