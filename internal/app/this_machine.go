package app

import (
	"os"
	"runtime"
	"strings"
	"sync"
)

var (
	localHostNameOnce sync.Once
	localHostNameVal  string
)

func localHostName() string {
	localHostNameOnce.Do(func() {

		if runtime.GOOS == "js" {
			localHostNameVal = ""
			return
		}
		h, err := os.Hostname()
		if err != nil {
			localHostNameVal = ""
			return
		}
		h, _, _ = strings.Cut(h, ".")
		localHostNameVal = printableTitle(strings.TrimSpace(h))
		return
	})
	return localHostNameVal
}

func thisMachineLabel() string {
	if n := localHostName(); n != "" {
		return n + " (this machine)"
	}
	return "this machine"
}

func thisMachineShort() string {
	if n := localHostName(); n != "" {
		return n
	}
	return "this machine"
}
