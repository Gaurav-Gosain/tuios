package federation

import (
	"context"
	"strings"
	"testing"
)

type hostReplyReader struct{ *strings.Reader }

func (r hostReplyReader) Write(p []byte) (int, error) { return len(p), nil }
func (r hostReplyReader) Close() error                { return nil }
func TestHostRejectsAnotherCallsReply(t *testing.T) {
	for _, tc := range []struct {
		line string
		ok   bool
	}{
		{`{"id":9,"result":"old"}`, false},
		{`{"id":1,"result":"current"}`, true},
		{`{"result":"legacy"}`, true},
	} {
		c := newCaller(hostReplyReader{strings.NewReader(tc.line + "\n")})
		got, err := c.call(context.Background(), "list-windows", nil, nil)
		if (err == nil) != tc.ok {
			t.Errorf("%s returned %q error %v", tc.line, got, err)
		}
	}
}
