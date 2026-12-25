//go:build !unix && !windows

package pathroot

import (
	"errors"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// RenameAcross moves a name between two open folders. This system cannot do
// that, so it always answers errors.ErrUnsupported.
func RenameAcross(_ *os.Root, _ string, _ *os.Root, _ string) error {
	return errfmt.Errorf("this system cannot move a file between two folders safely: %w", errors.ErrUnsupported)
}
