//go:build !unix

package app

import "os"

const openNonblock = 0

const openNoFollow = 0

func singleOwnedFile(os.FileInfo) bool { return false }
