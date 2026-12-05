package session

import "github.com/Gaurav-Gosain/tuios/internal/daemonclient"

// DaemonHandshake is what a daemon reports about itself during the hello
// exchange. See daemonclient.DaemonHandshake.
type DaemonHandshake = daemonclient.DaemonHandshake

// ProtocolMismatchError reports that the running daemon cannot speak the
// control protocol this client uses. See daemonclient.ProtocolMismatchError.
type ProtocolMismatchError = daemonclient.ProtocolMismatchError

func init() {
	daemonclient.HelloTerm = helloTerm
	daemonclient.DaemonPID = GetDaemonPID
}

func isConnectionGone(err error) bool { return daemonclient.IsConnectionGone(err) }
