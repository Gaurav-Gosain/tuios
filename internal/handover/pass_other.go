//go:build windows || js

package handover

import "errors"

// Pass is not possible here: a process cannot become another one.
func Pass(*State) (env string, err error) {
	return "", errors.New("this system cannot pass a window on")
}
