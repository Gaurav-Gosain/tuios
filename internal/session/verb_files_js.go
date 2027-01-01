//go:build js

package session

import "os"

const (
	oNoFollow = 0
	oNonBlock = 0
)

func holdPartFile(*os.File) error { return nil }

func claimStalePart(f *os.File) error { return lockFileExclusive(f) }

func syncData(f *os.File) error { return f.Sync() }
