//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package transcriptview

import "os"

func fileCtimeNano(os.FileInfo) int64 { return 0 }
