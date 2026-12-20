//go:build !unix

package loginenv

import (
	"errors"
	"time"
)

const supported = false

func run(string, []string, []string, time.Duration) ([]byte, error) {
	return nil, errors.New("not supported here")
}
