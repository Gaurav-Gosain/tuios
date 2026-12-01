package session

import (
	"encoding/json"
	"path/filepath"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/askpass"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/shimlink"
)

const askpassDefaultWait = 5 * time.Minute

const (
	askpassMaxPrompt  = 1024
	askpassMaxSecret  = 4096
	askpassMaxProgram = 512
)

// AskpassCancelled ends a prompt the person cancelled, or one whose program
// went away before the answer.
const AskpassCancelled = "cancelled"

// SecretAsk is what the secret dialog shows besides the asking pane. Nothing
// in it is the answer.
type SecretAsk struct {
	// Kind is the prompt's kind: passphrase, password, pin or secret
	// (internal/askpass).
	Kind string `json:"kind"`
	// Prompt is the prompt as the program wrote it.
	Prompt string `json:"prompt"`
	// Program is the command line of the program that asks, as the kernel
	// records it, with the passwords and tokens in it masked
	// (askpass.MaskCommandLine).
	Program string `json:"program,omitempty"`
}

func askpassPromptShown(s string) bool {
	if s == "" || len(s) > askpassMaxPrompt || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r != '\n' && r != '\t' && (!unicode.IsPrint(r) || InvisibleFormatRune(r)) {
			return false
		}
	}
	return true
}

// AskpassLinkName is the name tuios's askpass program runs by: a link to the
// tuios binary, which main runs as the askpass program when it is called by
// this name.
const AskpassLinkName = "tuios-askpass"

func (d *Daemon) installAskpassLink(socketPath string) {
	exe, err := d.agentProtoExecutable()
	if err != nil {
		return
	}
	link, err := shimlink.Install(filepath.Join(filepath.Dir(socketPath), "askpass"), AskpassLinkName, exe)
	if err != nil {
		LogBasic("The askpass link could not be made: %v. Programs in panes ask for passphrases on their terminal only.", err)
		return
	}
	d.manager.SetAskpassBin(link)
	d.manager.SetAskpassAgentsOn(d.agentsEnabled)
}

func askpassRefused(why string) *verbError {
	return hintedVerbError(ErrVerbForbidden, why, &VerbHint{Detail: "Nothing was asked. Answer the prompt in a terminal where you can type."})
}

func (d *Daemon) verbAskpass(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Prompt   string `json:"prompt"`
		Timeout  int    `json:"timeout"`
		Terminal bool   `json:"terminal"`
		NoInbox  bool   `json:"no_inbox"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if !askpassPromptShown(p.Prompt) || p.Timeout < 0 {
		return nil, invalidParam("prompt", "prompt is required: printable text, at most 1024 bytes. timeout is milliseconds, not negative")
	}
	wait := askpassDefaultWait
	if p.Timeout > 0 {
		wait = min(time.Duration(p.Timeout)*time.Millisecond, MaxAskWait)
	}
	if cs == nil || cs.viaLink || !d.agentsEnabled() {
		return nil, askpassRefused("askpass asks in the Inbox of this machine: it is refused over a link and with the agent features off")
	}
	_, own := d.peerPane(cs)
	read := askpass.Read(p.Prompt)
	item := AttentionItem{Summary: attentionText(read.Text, attentionMaxSummary), Secret: &SecretAsk{Kind: read.Kind, Prompt: read.Text}}
	w, placed := d.placeOnPane(own, &item)
	if own == "" || !placed {
		return nil, askpassRefused("askpass is for a program inside a pane of this daemon")
	}
	switch {
	case p.Terminal && !isAgentWindow(w):
		return map[string]any{"type": "askpass", "status": "terminal"}, nil
	case p.NoInbox:
		return map[string]any{"type": "askpass", "status": "no_inbox"}, nil
	}
	if ppid, ok := askpassParent(cs.peerPID); ok {
		item.Secret.Program = attentionText(askpass.MaskCommandLine(askingProgram(ppid)), askpassMaxProgram)
	}
	hold, err := d.attention.openAsk(item, true)
	if err != nil {
		return nil, hintedVerbError(ErrVerbRateLimited, "the prompt could not be opened: "+err.Error(), nil)
	}
	LogBasic("Secret prompt %s opened for pane %s", hold.id, shortID(own))

	stop := make(chan struct{})
	defer close(stop)
	gone := askpassWatch(cs.peerPID, stop)
	asker := make(<-chan struct{})
	if ppid, ok := askpassParent(cs.peerPID); ok && ppid > 1 {
		asker = askpassWatch(ppid, stop)
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	var out askOutcome
	select {
	case out = <-hold.done:
	case <-timer.C:
		out, _ = d.attention.closeAsk(hold, approvalEndTimeout)
	case <-gone:
		out, _ = d.attention.closeAsk(hold, AskpassCancelled)
	case <-asker:
		out, _ = d.attention.closeAsk(hold, AskpassCancelled)
	case <-d.ctx.Done():
		out, _ = d.attention.closeAsk(hold, askEndShutdown)
	}
	LogBasic("Secret prompt %s ended: %s", hold.id, out.Reason)
	res := askpassReply{"type": "askpass", "request_id": hold.id, "status": out.Reason}
	if out.Reason == AskAnswered {
		select {
		case b := <-hold.secret:
			res["secret"] = b
		default:
			res["status"] = AskpassCancelled
		}
	}
	return res, nil
}

type askpassReply map[string]any

func (r askpassReply) MarshalJSON() ([]byte, error) {
	data, err := jsonx.Marshal(map[string]any(r))
	if b, ok := r["secret"].([]byte); ok {
		clear(b)
	}
	return data, err
}

func (a *attentionStore) answerSecret(requestID string, secret []byte, cancel bool, by string) (applied bool, reason string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	hold, open := a.asks[requestID]
	if !open || hold.secret == nil {
		prev, settled := a.askSettled[requestID]
		return false, prev.Reason, settled && !open
	}
	if cancel {
		a.closeLocked(hold.itemID, AskpassCancelled)
		return true, AskpassCancelled, true
	}
	hold.secret <- append([]byte(nil), secret...)
	a.endAskLocked(requestID, askOutcome{Reason: AskAnswered, By: by})
	a.closeLocked(hold.itemID, AttentionClosedAnswered)
	return true, AskAnswered, true
}
