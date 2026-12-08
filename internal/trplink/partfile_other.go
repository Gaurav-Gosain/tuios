//go:build !unix

package trplink

import "io/fs"

const noFollow = 0

func ownedAlone(fs.FileInfo) bool { return true }
