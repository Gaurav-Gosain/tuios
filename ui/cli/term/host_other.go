//go:build windows || js || wasip1

package term

import "os"

func resizes() (<-chan os.Signal, func()) {
	return nil, func() {}
}
