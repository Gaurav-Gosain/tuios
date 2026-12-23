//go:build unix

package term

import (
	"errors"
	"os"
	"syscall"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func TestRunEndsWhenTheSystemAsks(t *testing.T) {
	th := token.MustDerive(token.Seeds{Accent: token.Hex("#bb9af7")}).Fit(token.TrueColor)
	for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		h := &Host{Frame: ui.NewFrame(20, 4, th), enc: cell.NewEncoder(cell.DefaultCaps), events: make(chan uv.Event), posted: make(chan ui.Event, 8)}
		drawn, done := make(chan struct{}, 9), make(chan error, 1)
		go func() {
			done <- h.Run(func(*ui.Frame) { drawn <- struct{}{} }, func(ui.Event) bool { return false })
		}()
		<-drawn
		if err := syscall.Kill(os.Getpid(), s); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if !errors.Is(err, ErrStopped) {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%v does not end Run", s)
		}
	}
}
