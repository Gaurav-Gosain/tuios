package trpserver

import (
	"strings"
	"testing"

	"tuios.dev/trp/reach"
	"tuios.dev/trp/session"
)

func TestServerRelayFitsWelcome(t *testing.T) {
	const prefix = "https://127.0.0.1:1/"
	for _, size := range []int{512, 513} {
		u := prefix + strings.Repeat("x", size-len(prefix))
		s, err := New(Config{Listen: "127.0.0.1:0", Relays: []reach.Relay{{URL: u}}})
		if err != nil {
			if size <= 512 || !strings.Contains(err.Error(), "512") {
				t.Fatalf("The server rejected %d bytes. Error %v", size, err)
			}
			continue
		}
		_ = s.ln.Shutdown()
		_ = s.paths.Close()
		w := session.Welcome{Relays: s.Relays()}
		var got session.Welcome
		if err := got.Decode(w.Append(nil)); err != nil {
			t.Fatalf("The server accepts %d bytes. The client rejects Welcome with %v.", size, err)
		}
	}
}
