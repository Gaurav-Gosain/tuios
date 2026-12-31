package session

import (
	"github.com/charmbracelet/x/xpty"
	"testing"
)

type endedHostedPty struct {
	xpty.Pty
	resizes int
}

func (p *endedHostedPty) Resize(int, int) error   { p.resizes++; return nil }
func (p *endedHostedPty) Size() (int, int, error) { return 80, 24, nil }
func (p *endedHostedPty) Close() error            { return nil }
func TestHostedResizeStopsAtPaneEnd(t *testing.T) {
	p := new(endedHostedPty)
	hp := &hostedPane{pty: p}
	if err := hp.resize(100, 30, 0, 0); err != nil || p.resizes != 1 {
		t.Fatalf("live resize: %v calls %d", err, p.resizes)
	}
	hp.close()
	err := hp.resize(50, 15, 0, 0)
	hp.keepWinsize()
	if err == nil || p.resizes != 1 {
		t.Fatalf("closed pane accepted resize: %v calls %d", err, p.resizes)
	}
}
