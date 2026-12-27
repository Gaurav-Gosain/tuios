//go:build !darwin && !freebsd && !openbsd && !netbsd && !dragonfly && !linux

package hostinput

import "os"

func waiting(*os.File) int { return 0 }

const waitsForReadiness = false
