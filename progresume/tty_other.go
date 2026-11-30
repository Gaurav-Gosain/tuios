//go:build !unix && !windows

package progresume

import (
	"errors"
	"io"
)

func openTTY() (io.Writer, error) {
	return nil, errors.New("progresume: this system has no controlling terminal")
}
