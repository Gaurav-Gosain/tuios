//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package watchtask

import "os"

func keysMode(*os.File) func() { return func() {} }
