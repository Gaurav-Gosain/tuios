package rexclient

import (
	"errors"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// TestedRevision is the Rex API revision tuios is tested against. On an
// older server, or one that does not say its revision, Supports is false, so
// tuios keeps to the calls it made before it learned to check.
const TestedRevision = 26

// CallError is an error reply from the Rex server, such as method_not_found.
type CallError struct {
	Code    string
	Message string
}

func (e *CallError) Error() string { return e.Code + ": " + e.Message }

// ErrorCode returns the Rex error code of err, "" when err is not a reply
// from the server.
func ErrorCode(err error) string {
	var ce *CallError
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

// Revision returns the server's api_revision. The first call reads it with
// server.version, and 0 means the server did not say.
func (c *Control) Revision() int {
	c.revOnce.Do(func() {
		raw, err := c.CallWithin("server.version", nil, 5*time.Second)
		if err != nil {
			return
		}
		var v struct {
			APIRevision int `json:"api_revision"`
		}
		if jsonx.Unmarshal(raw, &v) == nil {
			c.rev = v.APIRevision
		}
	})
	return c.rev
}

// Supports reports whether tuios may call method on this connection: the
// server is at TestedRevision or newer, and no call to method failed with
// method_not_found. Code that adds a call to Rex checks it first and keeps
// its old behaviour when it is false.
func (c *Control) Supports(method string) bool {
	if c.Revision() < TestedRevision {
		return false
	}
	_, gone := c.missing.Load(method)
	return !gone
}
