package phone

import (
	"slices"
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// LockShow says what a locked screen shows of a request.
type LockShow int

const (
	// LockKind shows the agent and the kind of question.
	LockKind LockShow = iota
	// LockFull shows the question too.
	LockFull
	// LockNothing shows no request.
	LockNothing
)

// LockRule is what the person lets a locked screen show and do.
type LockRule struct {
	Show LockShow `json:"show,omitempty"`
	// Allow lets a touch answer without an unlock. It counts only when the
	// screen shows the full question.
	Allow bool `json:"allow,omitempty"`
}

// AlertOpen is the id of the button that opens the request in the app.
const AlertOpen = "open"

const lockButtons = 3

// Locked is al, the notification about r, as a locked screen shows it. It is
// false when the screen shows nothing. A person cannot allow there what the
// screen does not show, so the short form has only the button that refuses.
func (al Alert) Locked(r Row, rule LockRule) (Alert, bool) {
	if rule.Show != LockKind && rule.Show != LockFull {
		return Alert{}, false
	}
	full := rule.Show == LockFull
	out := Alert{Title: al.Title, Body: al.Body}
	if !full {
		out.Title, out.Body = r.Name()+" "+kindWords(r.Item), "Open it to read it and answer."
		if al.Denied != "" {
			out.Body = al.Denied
		}
	}
	for _, x := range al.Actions {
		if x.Hint != "" || !full && !x.Refuses {
			continue
		}
		x.Unlocked = x.Refuses || rule.Allow
		out.Actions = append(out.Actions, x)
	}
	if len(out.Actions) < lockButtons {
		out.Actions = append(out.Actions, AlertAction{ID: AlertOpen, Label: "Open"})
	}
	return out, true
}

func kindWords(it *dc.AttentionItem) string {
	switch {
	case isPlan(it):
		return "asks you to approve a plan"
	case it.Kind != dc.AttentionApproval:
		return "asks a question"
	case isHeldEdit(it):
		return "asks to change a file"
	}
	tool, _, ok := strings.Cut(summary(it), ":")
	switch {
	case ok && slices.Contains([]string{"Bash", "Shell", "shell", "bash", "exec"}, tool):
		return "asks to run a command"
	case ok && slices.Contains([]string{"Edit", "Write", "MultiEdit", "NotebookEdit"}, tool):
		return "asks to change a file"
	}
	return "asks for permission"
}
