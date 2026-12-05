package session

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestClientAttentionItemMatchesTheDaemons holds the client's copy of an
// Inbox item to the daemon's: every JSON field the daemon writes, the client
// can read, under the same name. The client keeps its own type because the
// daemon's carries state of the queue that no client sees. The way it could
// pass wrongly: both types lose the same field. The daemon's type is the one
// list-attention encodes, so a field gone from it is gone from the wire too.
func TestClientAttentionItemMatchesTheDaemons(t *testing.T) {
	names := func(v any) []string {
		var out []string
		rt := reflect.TypeOf(v)
		for f := range rt.Fields() {
			if !f.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			out = append(out, name)
		}
		slices.Sort(out)
		return out
	}
	daemon, client := names(AttentionItem{}), names(daemonclient.AttentionItem{})
	if !slices.Equal(daemon, client) {
		t.Fatalf("the Inbox item fields differ.\ndaemon: %v\nclient: %v\nAdd the field to internal/daemonclient/types.go too.", daemon, client)
	}
}
