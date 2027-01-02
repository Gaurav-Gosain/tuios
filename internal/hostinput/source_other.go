//go:build !linux && !darwin

package hostinput

import (
	"io"
	"os"

	"github.com/muesli/cancelreader"
)

func openSource(f *os.File) (io.Reader, error) { return cancelreader.NewReader(f) }
