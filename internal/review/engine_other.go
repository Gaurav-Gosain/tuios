//go:build !unix

package review

import "os"

const openNoWait = 0

func fillSys(*fingerprint, os.FileInfo) {}
