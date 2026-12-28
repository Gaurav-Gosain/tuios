package session

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

type focusChangesMode struct{ recordingPane }

func (p *focusChangesMode) Write(data []byte) (int, error) {
	if string(data) == focusInReport {
		p.bracketed = false
	}
	return p.recordingPane.Write(data)
}

func TestPasteModeAtWrite(t *testing.T) {
	for _, when := range []string{"focus", "guard"} {
		t.Run(when, func(t *testing.T) {
			p := &focusChangesMode{recordingPane{focus: when == "focus", bracketed: true}}
			in := harness.DefaultInputProfile()
			in.FocusBeforeSubmit = true
			ctx := withPasteGuard(context.Background(), func(bracket bool) *verbError {
				if !bracket {
					return inputHeld("bracketed paste is off")
				}
				if when == "guard" {
					p.bracketed = false
				}
				return nil
			})
			_, err := submitPromptStamped(ctx, p, "one\ntwo", in, time.Millisecond, time.Millisecond)
			got, _ := p.recorded()
			want := ""
			if when == "focus" {
				want = focusInReport
			}
			if err == nil || strings.Join(got, "") != want {
				t.Fatalf("writes %q, error %v", got, err)
			}
		})
	}
}

// TestRunFollowsAShellThatTurnsPasteModeOn: fish turns bracketed paste on a
// moment after its prompt mark, so run types its command in the new mode.
func TestRunFollowsAShellThatTurnsPasteModeOn(t *testing.T) {
	p := &recordingPane{}
	ctx := withPasteGuard(context.Background(), func(bool) *verbError {
		p.bracketed = true
		return nil
	})
	err := typeRunCommand(ctx, p, "echo hi")
	got, _ := p.recorded()
	if want := bracketedPasteStart + "echo hi" + bracketedPasteEnd + "\r"; err != nil || strings.Join(got, "") != want {
		t.Fatalf("writes %q, error %v, want %q", got, err, want)
	}
}

func TestHumanInputPrecedesTheGuardedWrite(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 100 * time.Millisecond
	human := strings.Repeat("x", largeFrame+1)
	var frame bytes.Buffer
	if err := WritePTYInput(&frame, p.pty.ID, []byte(human)); err != nil {
		t.Fatal(err)
	}
	msg, err := ReadMessage(&frame)
	if err != nil {
		t.Fatal(err)
	}
	cs := &connState{sessionID: p.sess.ID}
	p.pty.inputMu.Lock()
	unlock := sync.OnceFunc(p.pty.inputMu.Unlock)
	defer unlock()
	written := make(chan error, 1)
	go func() { written <- p.d.handleInput(cs, msg) }()
	eventually(t, "the admitted human writer took the large slot", time.Second, func() bool {
		return p.pty.largeSince.Load() != 0
	})
	params := mustJSON(map[string]any{"session": "proof", "window": p.window, "text": "automatic", "submit": true, "wait": true})
	finished := make(chan *verbError, 1)
	go func() {
		_, err := p.d.verbSendText(&connState{}, params)
		finished <- err
	}()
	eventually(t, "the automatic writer took the hold", time.Second, p.pty.deliveryHold.on.Load)
	p.pty.deliveryHold.wait()
	unlock()
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	verr := <-finished
	eventually(t, "the pane read the human input", time.Second, func() bool { return len(p.received()) >= len(human) })
	if got := p.received(); got != human || verr == nil || verr.Code != ErrVerbAgentBlocked {
		t.Fatalf("got %d bytes, want only %d human bytes, error %v", len(got), len(human), verr)
	}
}
