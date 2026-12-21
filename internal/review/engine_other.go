//go:build !unix

package review

import "os"

func fillSys(*fingerprint, os.FileInfo) {}
