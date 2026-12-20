//go:build !unix

package direnv

import "os"

func openNoFollow(path string) (*os.File, error) {
	// #nosec G304 - the caller reads a .tuios-env file on purpose.
	return os.Open(path)
}
