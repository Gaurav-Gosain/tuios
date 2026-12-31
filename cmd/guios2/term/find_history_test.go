package term

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

type findLink struct {
	*fakeLink
	release chan struct{}
	started chan struct{}
	stopped chan struct{}
}

func (l *findLink) FetchSearchHistory(ctx context.Context, t client.HistoryHolder, _ int) (bool, error) {
	defer close(l.stopped)
	close(l.started)
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-l.release:
	}
	_, err := t.PrependHistory([]byte("archive target\r\n" + strings.Repeat("earlier output\r\n", 49999)))
	return false, err
}

func findRig(t *testing.T) (*copyRig, *findLink) {
	t.Helper()
	l := &findLink{release: make(chan struct{}), started: make(chan struct{}), stopped: make(chan struct{})}
	k := newCopyRig(t, func(k *copyRig) {
		l.fakeLink = k.l
		k.p.open = func() (link, error) { return l, nil }
	})
	k.p.Find()
	k.tt.Frame()
	k.tt.Type("archive")
	k.tt.Frame()
	return k, l
}

func TestFindLoadsOlderHistory(t *testing.T) {
	k, l := findRig(t)
	if !settle(k.tt, func() bool { return k.tt.HasText("Searching…") }) {
		t.Fatal(k.tt.Texts())
	}
	k.tt.Type(" target")
	k.tt.Frame()
	if k.p.findQuery.Peek() != "archive target" {
		t.Fatal("blocked while fetching")
	}
	close(l.release)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && k.p.found.Peek().Total == 0 {
		k.tt.Advance(16 * time.Millisecond)
		time.Sleep(time.Millisecond)
	}
	term := k.p.Terminal()
	if k.p.found.Peek().Total != 1 || !term.Viewport().AtBottom || term.HistoryRows() < 50000 {
		t.Fatal(k.p.found.Peek(), term.Viewport())
	}
	start := time.Now()
	k.tt.Type("z")
	k.tt.Frame()
	t.Log("typing with 50000 rows", time.Since(start))
	if k.p.findQuery.Peek() != "archive targetz" {
		t.Fatal("lost a key")
	}
}

func TestFindCancelsHistory(t *testing.T) {
	k, l := findRig(t)
	select {
	case <-l.started:
	case <-time.After(time.Second):
		t.Fatal("no history request")
	}
	k.p.CloseFind()
	select {
	case <-l.stopped:
	case <-time.After(time.Second):
		t.Fatal("request continued after closing Find")
	}
}
