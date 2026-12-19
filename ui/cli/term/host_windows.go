//go:build windows

package term

import "os"

func resizes() (<-chan os.Signal, func()) {
	return nil, func() {}
}
