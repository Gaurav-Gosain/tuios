package session

import (
	"tuios.dev/vt"

	"context"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

const (
	bracketedPasteStart = "\x1b[200~"
	bracketedPasteEnd   = "\x1b[201~"
)

const focusInReport = "\x1b[I"

const promptSubmitMaxWait = 300 * time.Millisecond

const promptSubmitQuiet = 80 * time.Millisecond

const promptSubmitPoll = 10 * time.Millisecond

const inputLiveMaxWait = 15 * time.Second

const inputLiveQuiet = 150 * time.Millisecond

const inputLivePoll = 20 * time.Millisecond

type promptPane interface {
	Write([]byte) (int, error)
	BracketedPasteOn() bool
	LastOutput() int64
	FocusReportingOn() bool
}

// BracketedPasteOn reports whether the application in the pane has turned on
// bracketed paste mode (DECSET 2004), as the daemon's emulator last read it.
func (p *PTY) BracketedPasteOn() bool {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return p.terminal != nil && p.terminal.BracketedPasteEnabled()
}

// FocusReportingOn reports whether the application in the pane has turned on
// focus event reporting (DECSET 1004), as the daemon's emulator last read it.
func (p *PTY) FocusReportingOn() bool {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return p.terminal != nil && p.terminal.FocusReportingEnabled()
}

func (d *Daemon) inputProfileFor(sess *Session, windowID string) harness.InputProfile {
	reg := d.agentMatcher.registry
	if reg == nil || sess == nil {
		return harness.DefaultInputProfile()
	}
	sess.stateMu.RLock()
	hid := ""
	for i := range sess.state.Windows {
		if sess.state.Windows[i].ID == windowID {
			hid = sess.state.Windows[i].AgentHarness
			break
		}
	}
	sess.stateMu.RUnlock()
	return reg.InputProfile(hid)
}

func submitPrompt(ctx context.Context, pane promptPane, text string, in harness.InputProfile) (time.Time, error) {
	return submitPromptStamped(ctx, pane, text, in, promptSubmitQuiet, promptSubmitMaxWait)
}

func submitPromptStamped(ctx context.Context, pane promptPane, text string, in harness.InputProfile, quiet, maxWait time.Duration) (time.Time, error) {
	return submitPastesStamped(ctx, pane, []string{text}, in, quiet, maxWait)
}

func submitPastes(ctx context.Context, pane promptPane, pastes []string, in harness.InputProfile) (time.Time, error) {
	return submitPastesStamped(ctx, pane, pastes, in, promptSubmitQuiet, promptSubmitMaxWait)
}

var errPasteModeChanged = inputHeld("the paste mode changed")

var errOtherTyped = newVerbError(ErrVerbAgentBlocked, "Another sender typed in the pane before Enter. The text is in the prompt box and is not sent. Check the pane before you try again.")

var errStaleMail = newVerbError(ErrVerbAgentBlocked, "The mail changed. Check the inbox before you try again.")

type mailGuardKey struct{}

func withMailGuard(ctx context.Context, check func() bool) context.Context {
	return context.WithValue(ctx, mailGuardKey{}, check)
}

func checkMailGuard(ctx context.Context) *verbError {
	if check, ok := ctx.Value(mailGuardKey{}).(func() bool); ok && !check() {
		return errStaleMail
	}
	return nil
}

type submitGuardKey struct{}

type pasteGuardKey struct{}

func withPasteGuard(ctx context.Context, check func(bool) *verbError) context.Context {
	return context.WithValue(ctx, pasteGuardKey{}, check)
}

func withSubmitGuard(ctx context.Context, check func() *verbError) context.Context {
	return context.WithValue(ctx, submitGuardKey{}, check)
}

func submitPastesStamped(ctx context.Context, pane promptPane, pastes []string, in harness.InputProfile, quiet, maxWait time.Duration) (time.Time, error) {
	if in.SubmitKey == "" {
		in.SubmitKey = "\r"
	}
	if h, ok := pane.(deliveryHolder); ok {
		held, release := h.holdForDelivery()
		defer release()
		pane = held
	}
	check, _ := ctx.Value(pasteGuardKey{}).(func(bool) *verbError)
	bracketed := func() bool { return in.BracketedPaste && pane.BracketedPasteOn() }
	if in.FocusBeforeSubmit && pane.FocusReportingOn() {
		err := writePromptBytes(pane, []byte(focusInReport), func() *verbError {
			if check != nil && len(pastes) > 0 {
				if verr := check(bracketed()); verr != nil {
					return verr
				}
			}
			return checkMailGuard(ctx)
		}, nil)
		if err != nil {
			return time.Time{}, errfmt.Errorf("failed to report focus: %w", err)
		}
	}
	held, counted := pane.(heldPTY)
	pasted, typed := false, uint64(0)
	alone := func() *verbError {
		if counted && pasted && held.p.typedSeq.Load() != typed {
			return errOtherTyped
		}
		return nil
	}
	for _, text := range pastes {
		body := promptBody(text)
		if body == "" && len(pastes) > 1 {
			continue
		}
		bracket := bracketed()
		if bracket {
			body = bracketedPasteStart + body + bracketedPasteEnd
		}
		pastedAt := time.Now()
		if body != "" {
			err := writePromptBytes(pane, []byte(body), func() *verbError {
				if verr := alone(); verr != nil {
					return verr
				}
				if check != nil {
					if verr := check(bracket); verr != nil {
						return verr
					}
					if now := bracketed(); now != bracket {
						if verr := check(now); verr != nil {
							return verr
						}
						return errPasteModeChanged
					}
				}
				if verr := checkMailGuard(ctx); verr != nil {
					return verr
				}
				pastedAt = time.Now()
				return nil
			}, func() {
				if counted {
					pasted, typed = true, held.p.typedSeq.Load()
				}
			})
			if err != nil {
				return time.Time{}, errfmt.Errorf("failed to write the prompt: %w", err)
			}
			check = nil
		}
		if err := waitPasteTaken(ctx, pane, pastedAt, quiet, maxWait); err != nil {
			return time.Time{}, err
		}
	}
	var submittedAt time.Time
	err := writePromptBytes(pane, []byte(in.SubmitKey), func() *verbError {
		if check, _ := ctx.Value(submitGuardKey{}).(func() *verbError); check != nil {
			if verr := check(); verr != nil {
				return verr
			}
		}
		if verr := alone(); verr != nil {
			return verr
		}
		if verr := checkMailGuard(ctx); verr != nil {
			return verr
		}
		submittedAt = time.Now()
		return nil
	}, nil)
	if err != nil {
		if submittedAt.IsZero() {
			return time.Time{}, errfmt.Errorf("the prompt was pasted and not submitted: %w", err)
		}
		return time.Time{}, errfmt.Errorf("failed to submit the prompt: %w", err)
	}
	return submittedAt, nil
}

func writePromptBytes(pane promptPane, data []byte, check func() *verbError, after func()) error {
	if h, ok := pane.(heldPTY); ok {
		_, err := h.p.writeNow(data, check, after)
		return err
	}
	if verr := check(); verr != nil {
		return verr
	}
	_, err := pane.Write(data)
	return err
}

func promptBody(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = vt.SanitizePaste(text)
	return strings.TrimRight(text, "\n")
}

func waitPasteTaken(ctx context.Context, pane promptPane, pastedAt time.Time, quiet, maxWait time.Duration) error {
	deadline := pastedAt.Add(maxWait)
	ticker := time.NewTicker(promptSubmitPoll)
	defer ticker.Stop()
	for {
		now := time.Now()
		if !now.Before(deadline) {
			return nil
		}
		if last := pane.LastOutput(); last > pastedAt.UnixNano() && now.UnixNano()-last >= int64(quiet) {
			return nil
		}
		select {
		case <-ctx.Done():
			return errfmt.Errorf("the prompt was pasted and not submitted: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitInputLive(ctx context.Context, pane promptPane, in harness.InputProfile, quiet, maxWait time.Duration) error {
	if !in.BracketedPaste {
		return nil
	}
	deadline := time.Now().Add(maxWait)
	ticker := time.NewTicker(inputLivePoll)
	defer ticker.Stop()
	for {
		now := time.Now()
		if !now.Before(deadline) {
			return nil
		}
		if pane.BracketedPasteOn() && now.UnixNano()-pane.LastOutput() >= int64(quiet) {
			return nil
		}
		select {
		case <-ctx.Done():
			return errfmt.Errorf("the prompt was not typed: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}
