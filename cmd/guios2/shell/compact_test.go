package shell

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"strings"
	"testing"
)

func TestRetryFitsShortWindow(t *testing.T) {
	st := store.New(nil)
	st.Conn.Set(store.Conn{Phase: store.Lost, Err: strings.Repeat("Failed to connect to the daemon. ", 10)})
	sh := New(st, Options{RetryConnect: func() {}})
	tt := ui.NewTester(sh.View, 480, 320)
	defer tt.Close()
	tt.Frame()
	r, ok := tt.Find("Try again")
	if !ok || r.Y < 0 || r.Y+r.H > 320 || r.H < 20 {
		t.Fatalf("retry %v", r)
	}
}
