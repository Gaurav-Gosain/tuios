package daemonclient

import (
	"bufio"
	"encoding/json"
	"net"
	"testing"
)

// TestAReplyKeepsItsNumbers: a time in nanoseconds has more digits than a
// float64 holds. The caller sends it back as a condition, so it must be exact.
func TestAReplyKeepsItsNumbers(t *testing.T) {
	const result = `{"stage_at":1798186228829228813,"title":"a"}`
	for reply, want := range map[string]string{`{"id":1,"result":` + result + `}`: result, `{"id":1}`: "null", `{"id":1,"result":null}`: "null"} {
		near, far := net.Pipe()
		go func() {
			_, _ = bufio.NewReader(far).ReadBytes('\n')
			_, _ = far.Write([]byte(reply + "\n"))
		}()
		c := &VerbClient{conn: near, r: bufio.NewReader(near)}
		got, err := c.Call("get-task", nil)
		if err != nil || string(got) != want {
			t.Errorf("%s gave %s, %v", reply, got, err)
		}
		if !json.Valid(got) {
			t.Errorf("%s gave no JSON: %s", reply, got)
		}
		_ = near.Close()
		_ = far.Close()
	}
}
