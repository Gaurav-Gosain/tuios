package daemonclient

import (
	"encoding/json"
	"errors"
	"time"
)

// Redialer makes calls on a connection that it dials when a call needs one,
// and dials again after a call that got no answer.
type Redialer struct {
	Client *VerbClient
	Dial   func() (*VerbClient, error)
}

// CallWithTimeout is VerbClient.CallWithTimeout on the kept connection.
func (l *Redialer) CallWithTimeout(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	if err := l.connect(); err != nil {
		return nil, err
	}
	raw, err := l.Client.CallWithTimeout(verb, params, timeout)
	if err != nil && !answered(err) {
		l.Close()
	}
	return raw, err
}

// CallEach calls verb once with each of params, many in one round trip, and
// hands each answer to answer in the order of params. The timeout is for each
// answer. Use it only for a call that is safe to run twice.
func (l *Redialer) CallEach(verb string, params []map[string]any, timeout time.Duration, answer func(i int, raw json.RawMessage, err error)) {
	for i := 0; i < len(params); {
		if err := l.connect(); err != nil {
			answer(i, nil, err)
			i++
			continue
		}
		for _, a := range l.Client.CallTogether(verb, params[i:], timeout) {
			again := VerbErrCode(a.Err) == ErrVerbUpgradeTryAgain
			if a.Err != nil && !answered(a.Err) || again {
				l.Close()
			}
			if again {
				a.Result, a.Err = l.CallWithTimeout(verb, params[i], timeout)
			}
			answer(i, a.Result, a.Err)
			i++
			if again {
				break
			}
		}
	}
}

// Close closes the kept connection. The next call dials a new one.
func (l *Redialer) Close() {
	_ = l.Client.Close()
	l.Client = nil
}

func (l *Redialer) connect() error {
	if l.Client != nil {
		return nil
	}
	c, err := l.Dial()
	if err != nil {
		return err
	}
	l.Client = c
	return nil
}

func answered(err error) bool {
	_, ok := errors.AsType[*VerbCallError](err)
	return ok
}
