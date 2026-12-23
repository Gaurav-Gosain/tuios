package transcriptview

import (
	"os"
	"strconv"
	"strings"
)

var procNetTCP = "/proc/net/tcp"

var overflowUIDFile = "/proc/sys/kernel/overflowuid"

func serverOwner(c serverSide, _ int) owner {
	uid := myUID()
	if uid == overflowUID() {
		return ownerOther
	}
	f, err := os.Open(procNetTCP)
	if err != nil {
		return ownerOther
	}
	defer func() { _ = f.Close() }()
	return procNetOwner(f, c, uid)
}

func overflowUID() int {
	b, err := os.ReadFile(overflowUIDFile)
	if err != nil {
		return 65534
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 65534
	}
	return n
}
