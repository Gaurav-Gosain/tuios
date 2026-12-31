//go:build !unix

package pathroot

import (
	"os"
	"path/filepath"
)

// PublishAcross installs a file only if the destination name is free.
func PublishAcross(src *os.Root, a string, dst *os.Root, b string) error {
	if err := os.Link(filepath.Join(src.Name(), a), filepath.Join(dst.Name(), b)); err != nil {
		return err
	}
	return src.Remove(a)
}
