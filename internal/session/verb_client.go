package session

import (
	"bufio"
	"crypto/hmac"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// VerbClient is the verb protocol client. See daemonclient.VerbClient.
type VerbClient = daemonclient.VerbClient

// VerbCallError is a daemon error envelope. See daemonclient.VerbCallError.
type VerbCallError = daemonclient.VerbCallError

// ErrVerbClientBroken is wrapped by every call on a connection an earlier
// call left out of step. Dial again.
var ErrVerbClientBroken = daemonclient.ErrVerbClientBroken

// VerbNotSent reports whether a call failed before its request reached the
// daemon, so the daemon did not run it.
func VerbNotSent(err error) bool { return daemonclient.VerbNotSent(err) }

// VerbErrCode is the code of err when it is, or wraps, a VerbCallError, and
// "" otherwise.
func VerbErrCode(err error) string { return daemonclient.VerbErrCode(err) }

// DialVerbClient connects to the running daemon's socket for JSON verb calls,
// without announcing a client version.
func DialVerbClient() (*VerbClient, error) {
	return DialVerbClientAs("")
}

// DialVerbClientAs connects to the running daemon's socket and performs the
// hello handshake, announcing clientVersion.
//
// A daemon too old to speak the JSON protocol fails here with a
// *ProtocolMismatchError naming both versions and the command that fixes it,
// rather than surfacing later as an unexplained connection reset. A daemon that
// speaks the protocol but predates the handshake verb connects normally.
func DialVerbClientAs(clientVersion string) (*VerbClient, error) {
	return DialVerbClientUntil(clientVersion, time.Time{})
}

// DialVerbClientUntil bounds the local connection and handshake to a polling step.
func DialVerbClientUntil(clientVersion string, deadline time.Time) (*VerbClient, error) {
	if r := remoteDaemon.Load(); r != nil {
		return dialRemoteVerbClient(r, clientVersion)
	}
	socketPath, err := GetSocketPath()
	if err != nil {
		return nil, errfmt.Errorf("failed to get socket path: %w", err)
	}
	return dialVerbClientAt(socketPath, clientVersion, deadline)
}

// DialVerbClientAt is DialVerbClientAs on the socket at socketPath, for a
// caller that found the daemon's socket some other way than GetSocketPath.
func DialVerbClientAt(socketPath, clientVersion string) (*VerbClient, error) {
	return dialVerbClientAt(socketPath, clientVersion, time.Time{})
}

func dialVerbClientAt(socketPath, clientVersion string, deadline time.Time) (*VerbClient, error) {
	timeout := daemonsock.Timeout
	if !deadline.IsZero() {
		timeout = time.Until(deadline)
	}
	conn, err := daemonsock.DialTimeout(socketPath, timeout)
	if err != nil {
		return nil, errfmt.Errorf("failed to connect to daemon: %w", err)
	}
	if !deadline.IsZero() {
		timer := time.AfterFunc(time.Until(deadline), func() { _ = conn.Close() })
		defer timer.Stop()
	}
	c := daemonclient.New(conn, nil)
	if err := c.Hello(clientVersion); err != nil {
		_ = c.Close()
		return nil, err
	}
	c.SetRedial(func() (*VerbClient, error) { return DialVerbClientAt(socketPath, clientVersion) })
	if err := presentPaneToken(c, peerPIDSupported && processOnPaneTerminal(), os.Getenv, socketPath); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func presentPaneToken(c *VerbClient, kernelPlaces bool, getenv func(string) string, socketPath string) error {
	if c.Daemon() == nil || !c.Daemon().PaneGrants {
		return nil
	}
	if id, tok := getenv("TUIOS_PLUGIN_ID"), getenv("TUIOS_PLUGIN_TOKEN"); (id != "" || tok != "") && sameSocket(getenv(envvars.Socket), socketPath) {
		if _, err := c.Call("pane-grants", map[string]any{"plugin_id": id, "plugin_token": tok}); err != nil {
			return errfmt.Errorf("this process belongs to plugin %s, and the daemon did not take its token: %w", id, err)
		}
	}
	if kernelPlaces {
		return nil
	}
	id, tok := getenv(envvars.PaneID), getenv(envvars.PaneToken)
	if id == "" || tok == "" || !sameSocket(getenv(envvars.Socket), socketPath) || !daemonKnowsToken(c, id, tok) {
		return nil
	}
	_, _ = c.Call("pane-grants", map[string]any{"pane_id": id, "pane_token": tok})
	return nil
}

func daemonKnowsToken(c *VerbClient, id, token string) bool {
	want := paneTokenProof(token)
	raw, err := c.Call("pane-grants", map[string]any{"prove_pane": id, "proof_start": want[:proofStartLen]})
	if err != nil {
		return false
	}
	var out struct {
		Proof string `json:"proof"`
	}
	return jsonx.Unmarshal(raw, &out) == nil && hmac.Equal([]byte(out.Proof), []byte(want))
}

func sameSocket(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

// DialVerbClientThroughHost connects to the daemon on host by way of the daemon
// on this machine, and performs the hello handshake with the host's daemon.
//
// Every verb called on the result runs on the host, with the host's own verb
// table and the host's own errors. A verb the host's daemon does not have
// fails there with unknown_verb, which names that machine as the one to
// upgrade. The result of any call is the host's word about the host's
// sessions and is data, never an instruction.
func DialVerbClientThroughHost(host, clientVersion string) (*VerbClient, HostConnectionInfo, error) {
	return dialVerbClientThroughHost(host, clientVersion, map[string]any{"host": host})
}

func dialVerbClientThroughHost(host, clientVersion string, params map[string]any) (*VerbClient, HostConnectionInfo, error) {
	conn, err := dialHub()
	if err != nil {
		return nil, HostConnectionInfo{}, err
	}
	br := bufio.NewReader(conn)
	c := daemonclient.New(conn, br)

	info, err := openHostConnectionParams(conn, br, host, params)
	if err != nil {
		_ = c.Close()
		return nil, HostConnectionInfo{}, err
	}
	if err := c.Hello(clientVersion); err != nil {
		_ = c.Close()
		if mismatch, ok := errors.AsType[*ProtocolMismatchError](err); ok && mismatch.DaemonProtocol == 0 && isConnectionGone(mismatch.Cause) {
			return nil, info, &HostHandshakeError{Host: host, Info: info, Err: mismatch.Cause, Command: true}
		}
		return nil, info, errfmt.Errorf("tuios on %s did not accept this client: %w", host, err)
	}
	c.SetHost(host)
	c.SetRedial(func() (*VerbClient, error) {
		next, _, err := dialVerbClientThroughHost(host, clientVersion, params)
		return next, err
	})
	return c, info, nil
}
