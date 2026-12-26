//go:build windows

package tmuxcompat

import "errors"

func (s *Shim) waitFor(Parsed) (string, []string, error) {
	return OutcomeUnsupported, nil, errors.New("wait-for: not supported on Windows")
}
