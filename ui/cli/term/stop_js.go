//go:build js || wasip1

package term

import "os"

func stops() (<-chan os.Signal, func()) {
	return nil, func() {}
}
