package session

import (
	"net"
	"os"
)

type paneJob struct {
	pidOf  func(net.Conn) int
	member func(pid int) (in, ok bool)
	works  bool
}

func (j *paneJob) fromPane(conn net.Conn) bool {
	pid := j.pidOf(conn)
	if pid <= 0 {
		return true
	}
	if pid == os.Getpid() {
		return false
	}
	in, ok := j.member(pid)
	return !ok || in
}

func isLocalSocket(conn net.Conn) bool {
	return conn != nil && conn.LocalAddr() != nil && conn.LocalAddr().Network() == "unix"
}
