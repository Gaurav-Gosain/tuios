//go:build !windows && !js

package session

import (
	"os"
	"testing"

	"github.com/charmbracelet/x/xpty"
)

// A hosted pane releases its slave on start. Closing the whole PTY calls
// Close on the same file again, after another open can reuse its number.
func TestHostedPaneCloseAfterSlaveReuse(t *testing.T) {
	p, err := xpty.NewUnixPty(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	slave := p.Slave().Fd()
	releaseSlave(p)
	next, err := os.Open(os.DevNull)
	_ = p.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if next.Fd() != slave {
		t.Skip("The kernel chose a different descriptor.")
	}
	if _, err := next.Stat(); err != nil {
		t.Fatalf("Closing the hosted pane closed the new file. %v", err)
	}
}
