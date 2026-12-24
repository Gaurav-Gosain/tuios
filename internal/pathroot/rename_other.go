//go:build !unix

package pathroot

import (
	"errors"
	"os"
)

func renameBetween(root *os.Root, from, to string, _ *os.Root, _ string, _ *os.Root, _ string) error {
	return root.Rename(from, to)
}

// RenameAcross moves a name between two open folders. This system cannot do
// that, so it always answers errors.ErrUnsupported.
func RenameAcross(_ *os.Root, _ string, _ *os.Root, _ string) error { return errors.ErrUnsupported }
