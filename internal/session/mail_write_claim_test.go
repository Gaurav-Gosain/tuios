package session

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func TestMailReadWhileInputIsBlocked(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
	p.d.mailWake.mu.Lock()
	p.d.mailWake.grace = time.Hour
	p.d.mailWake.mu.Unlock()
	p.d.queue.mu.Lock()
	p.d.queue.rest = time.Hour
	p.d.queue.mu.Unlock()
	id := p.mail("first")
	p.fireWake(t)
	e := p.queuedWake(t)
	_, undo, ok := e.recheck()
	if !ok {
		t.Fatal("missing claim")
	}
	defer undo()
	claim := e.claim
	ctx := withMailGuard(p.d.ctx, func() bool {
		return p.d.wakeStillCurrent(p.sess.ID, p.window, claim)
	})
	p.pty.inputMu.Lock()
	unlock := sync.OnceFunc(p.pty.inputMu.Unlock)
	defer unlock()
	done := make(chan error, 1)
	go func() {
		body := strings.Repeat("x", largeFrame+1)
		_, err := submitPastesStamped(ctx, p.pty, []string{body}, harness.DefaultInputProfile(), 0, 0)
		done <- err
	}()
	eventually(t, "the mail writer waits for the input lock", time.Second, func() bool {
		return p.pty.largeSince.Load() != 0
	})
	p.readNewest(t, id)
	unlock()
	err := <-done
	if !errors.Is(err, errStaleMail) || p.pty.largeSince.Load() != 0 {
		t.Fatalf("the blocked paste returned %v", err)
	}
	if _, err := p.pty.Write([]byte("end")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the reader passed the write", time.Second, func() bool {
		return strings.HasSuffix(p.received(), "end")
	})
	if got := p.received(); got != "end" {
		t.Fatalf("sent %d bytes after the read", len(got)-len("end"))
	}
}
