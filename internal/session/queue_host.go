package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const queueHostBudget = pasteHostedBudget

func (d *Daemon) queuePromptToHost(cs *connState, p queuePromptParams) (any, *verbError) {
	if cs != nil && (cs.viaLink || cs.paneOnly) {
		return nil, verbErrParam(ErrVerbForbidden, "queue-prompt with host is for a caller on this machine", "host", "It queues as this machine on another one. Nothing was queued.")
	}
	if d.paneAuthority(cs) != nil {
		return nil, verbErrParam(ErrVerbForbidden, "queue-prompt with host is refused from a pane", "host", "Nothing was queued. The far machine would see only this machine's link, not the pane's grants. Use send-agent-message with host to leave the agent mail.")
	}
	if p.Host == federation.LocalHostName {
		return nil, invalidParam("host", "host local is this machine: queue without host")
	}
	if verr := d.checkHostParam(p.Host); verr != nil {
		return nil, verr
	}
	if p.Session == "" || p.Window == "" {
		return nil, invalidParam("session", "a reply for another machine names the session and the window there")
	}
	if p.HumanNonce != "" && !d.humanNonceHeld(p.HumanNonce, cs) {
		return nil, newVerbError(ErrVerbNotHuman, "human_nonce does not belong to a client attached right now. Nothing was queued")
	}
	if p.Parts != nil {
		if _, _, verr := checkQueueParts(p.Parts); verr != nil {
			return nil, verr
		}
	}
	params := map[string]any{"session": p.Session, "window": p.Window}
	if p.Text != "" {
		params["text"] = p.Text
	}
	if p.Parts != nil {
		params["parts"] = p.Parts
	}
	if p.Expect != nil {
		params["expect"] = p.Expect
	}
	from := linkSelfName(d.hostedPaneHostName())
	if p.HumanNonce != "" {
		from = "the person on " + firstNonEmpty(from, "the hub")
	}
	if from != "" {
		params["from"] = from
	}
	ctx, cancel := context.WithTimeout(d.ctx, queueHostBudget)
	defer cancel()
	if p.ClientID != "" {
		params["client_id"] = p.ClientID
	}
	send := func(fields map[string]any) (json.RawMessage, error) {
		var raw json.RawMessage
		err := (fileEnd{d: d, host: p.Host}).callTimeout(ctx, "queue-prompt", fields, &raw, queueHostBudget)
		if far, ok := errors.AsType[*VerbCallError](err); ok && far.Code == ErrVerbForbidden && fields["parts"] != nil && p.Text != "" && !hasImageParts(p.Parts) && strings.Contains(far.Message, "does not allow files") {
			delete(fields, "parts")
			err = (fileEnd{d: d, host: p.Host}).callTimeout(ctx, "queue-prompt", fields, &raw, queueHostBudget)
		}
		return raw, err
	}
	raw, err := daemonclient.LinkedSend("queue-prompt", params, send, func(error) bool { return ctx.Err() == nil })
	var out map[string]any
	if err == nil {
		err = jsonx.Unmarshal(raw, &out)
	}
	if err != nil {
		if far, ok := errors.AsType[*VerbCallError](err); ok {
			return nil, hintedVerbError(far.Code, "queue-prompt on "+p.Host+": "+far.Message, refusedOn(far.Hint, p.Host))
		}
		return nil, verbErrDetail(ErrVerbHostUnreachable, "The host "+p.Host+" did not confirm the prompt. Check the queue and conversation before you send it again.", err.Error())
	}
	if out == nil {
		out = map[string]any{}
	}
	out["host"] = p.Host
	return out, nil
}

func (d *Daemon) queueHostRefusal(cs *connState, verb, host, session string) *verbError {
	if cs != nil && (cs.viaLink || cs.paneOnly) {
		return verbErrParamOnly(ErrVerbForbidden, verb+" with host is for a caller on this machine", "host")
	}
	if d.paneAuthority(cs) != nil {
		return verbErrParam(ErrVerbForbidden, verb+" with host is refused from a pane", "host", "The far machine would see only this machine's link, not the pane's grants.")
	}
	if host == federation.LocalHostName {
		return invalidParam("host", "host local is this machine: call "+verb+" without host")
	}
	if verr := d.checkHostParam(host); verr != nil {
		return verr
	}
	if session == "" {
		return invalidParam("session", verb+" for another machine names the session there")
	}
	return nil
}

func (d *Daemon) listQueuedOnHost(cs *connState, p listQueuedParams) (any, *verbError) {
	if verr := d.queueHostRefusal(cs, "list-queued", p.Host, p.Session); verr != nil {
		return nil, verr
	}
	params := map[string]any{"session": p.Session}
	if p.Window != "" {
		params["window"] = p.Window
	}
	ctx, cancel := context.WithTimeout(d.ctx, queueHostBudget)
	defer cancel()
	var out map[string]any
	if err := (fileEnd{d: d, host: p.Host}).callTimeout(ctx, "list-queued", params, &out, queueHostBudget); err != nil {
		return nil, queueHostError("list-queued", p.Host, err)
	}
	if out == nil {
		out = map[string]any{}
	}
	out["host"] = p.Host
	return out, nil
}

func (d *Daemon) cancelQueuedOnHost(cs *connState, p cancelQueuedParams) (any, *verbError) {
	if verr := d.queueHostRefusal(cs, "cancel-queued", p.Host, p.Session); verr != nil {
		return nil, verr
	}
	if p.HumanNonce != "" && !d.humanNonceHeld(p.HumanNonce, cs) {
		return nil, newVerbError(ErrVerbNotHuman, "human_nonce does not belong to a client attached right now. Nothing was dropped")
	}
	params := map[string]any{"session": p.Session}
	for k, v := range map[string]string{"window": p.Window, "id": p.ID} {
		if v != "" {
			params[k] = v
		}
	}
	if p.All {
		params["all"] = true
	}
	if p.IfNoQuestion {
		params["if_no_question"] = true
	}
	if p.Expect != nil {
		params["expect"] = p.Expect
	}
	ctx, cancel := context.WithTimeout(d.ctx, queueHostBudget)
	defer cancel()
	var out map[string]any
	if err := (fileEnd{d: d, host: p.Host}).callTimeout(ctx, "cancel-queued", params, &out, queueHostBudget); err != nil {
		return nil, queueHostError("cancel-queued", p.Host, err)
	}
	if out == nil {
		out = map[string]any{}
	}
	out["host"] = p.Host
	return out, nil
}

func queueHostError(verb, host string, err error) *verbError {
	if far, ok := errors.AsType[*VerbCallError](err); ok {
		return hintedVerbError(far.Code, verb+" on "+host+": "+far.Message, refusedOn(far.Hint, host))
	}
	return verbErrDetail(ErrVerbHostUnreachable, verb+": did not reach "+host+": "+err.Error(), "Check that the link to "+host+" is up and that its tuios is current.")
}
