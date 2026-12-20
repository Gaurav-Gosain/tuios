package session

import (
	"bufio"
	"net"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// HostConnectionInfo is what the local daemon said about the host as it
// opened the connection. See daemonclient.HostConnectionInfo.
type HostConnectionInfo = daemonclient.HostConnectionInfo

// HostConnectError reports a connection to a host that the local daemon
// could not open. See daemonclient.HostConnectError.
type HostConnectError = daemonclient.HostConnectError

func openHostConnectionOn(conn net.Conn, br *bufio.Reader, host string) (HostConnectionInfo, error) {
	return openHostConnectionAgent(conn, br, host, "")
}

func openHostConnectionAgent(conn net.Conn, br *bufio.Reader, host, agent string) (HostConnectionInfo, error) {
	return openHostConnectionParams(conn, br, host, hostConnectionParams(host, agent, false))
}

func hostConnectionParams(host, agent string, attach bool) map[string]any {
	params := map[string]any{"host": host}
	if agent != "" {
		params["ssh_auth_sock"] = agent
	}
	if attach {
		params["attach"] = true
	}
	return params
}

func openHostConnectionParams(conn net.Conn, br *bufio.Reader, host string, params map[string]any) (HostConnectionInfo, error) {
	return daemonclient.OpenHostConnection(conn, br, host, params)
}

func readLimitedLine(br *bufio.Reader, limit int) ([]byte, error) {
	return daemonclient.ReadLimitedLine(br, limit)
}
