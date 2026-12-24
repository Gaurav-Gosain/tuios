package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

type trpRefusal struct {
	reason string
	text   string
	fix    string
	ended  bool
	value  func(string) string
}

const runAgain = "run this command again."

var trpRefusals = []trpRefusal{
	{reason: trplink.ReasonLinkOnly, text: "tuios paired this SSH key, so it opens host links only", fix: "add the machine to [hosts] in the config on this machine. Then run 'tuios attach --host NAME'."},
	{reason: trplink.ReasonSessions, text: "this key holds too many sessions on the server", fix: "close a 'tuios connect' that uses this key. Then " + runAgain},
	{reason: trplink.ReasonVerbs, text: "this key runs too many verbs at the same time", fix: "wait until another command of this key ends. Then " + runAgain},
	{reason: trplink.ReasonConns, text: "this key holds too many connections to the daemon", fix: "close an attach or an events stream of this key. Then " + runAgain},
	{reason: trplink.ReasonAttaches, text: "this key holds too many attaches", fix: "close an attach of this key. Then " + runAgain},
	{reason: trplink.ReasonMemory, text: "the attaches of this key use all the memory that the server allows", fix: "close an attach of this key. Then " + runAgain},
	{reason: trplink.ReasonSessionGone, text: "the server ended the session while the client resumed it", fix: runAgain, ended: true},
	{reason: trplink.ReasonSessionEnd, text: "the server ended the session", fix: runAgain, ended: true},
	{reason: trplink.ReasonDaemonEnd, text: "the daemon on the server ended the attach", fix: runAgain, ended: true},
	{reason: trplink.ReasonAttachEnd, text: "the server ended the attach", fix: runAgain, ended: true},
	{reason: trplink.ReasonDaemonDown, text: "it cannot reach its tuios daemon", fix: "start tuios on the server. Then " + runAgain},
	{reason: trplink.ReasonFamily, text: "it does not support this type of stream", fix: "update tuios on the server."},
	{reason: trplink.ReasonForwards, text: "the session has too many forwards open", fix: "close a forwarded connection. Then " + runAgain},
	{reason: trplink.ReasonPort, text: "nothing answers on port VALUE of the server", fix: "start the program that uses port VALUE on the server.", value: refusedPort},
	{reason: trplink.ReasonTokenFamily, text: "an agent token cannot open this type of stream", fix: "connect with an SSH key in place of the agent token."},
	{reason: trplink.ReasonTokenStream + trptoken.StreamForward, text: "the agent token does not allow the stream forward", fix: "on the server, make a token with 'tuios server token create --stream forward --port PORT'."},
	{reason: trplink.ReasonTokenStream, text: "the agent token does not allow the stream VALUE", fix: "on the server, make a token with 'tuios server token create --stream VALUE'.", value: refusedStream},
	{reason: trplink.ReasonTokenPort, text: "the agent token does not allow a forward to port VALUE", fix: "on the server, make a token with 'tuios server token create --stream forward --port VALUE'.", value: refusedPort},
	{reason: trplink.ReasonTokenGrants, text: "the daemon did not take the grants of the agent token", fix: "on the server, make a new token with 'tuios server token create'."},
}

func refusedPort(s string) string {
	digits, _, _ := strings.Cut(s, " ")
	n, err := strconv.ParseUint(digits, 10, 16)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

func refusedStream(s string) string {
	if slices.Contains([]string{trptoken.StreamAttach, trptoken.StreamTransfer}, s) {
		return s
	}
	return ""
}

func explainRefusal(addr string, err error) error {
	reason, refused := trpclient.Refusal(err)
	for _, r := range trpRefusals {
		rest, ok := strings.CutPrefix(reason, r.reason)
		if !ok {
			continue
		}
		text, fix := r.text, r.fix
		if r.value != nil {
			v := r.value(rest)
			if v == "" {
				continue
			}
			text, fix = strings.ReplaceAll(text, "VALUE", v), strings.ReplaceAll(fix, "VALUE", v)
		}
		what := "The server at " + addr + " refused the request: "
		if r.ended {
			what = "The connection to the server at " + addr + " ended: "
		}
		return &diagnosticError{What: what + text + ".", Fix: fix, Err: err}
	}
	clean := trplink.CleanReason(reason)
	switch {
	case refused:
		d := &diagnosticError{What: "The server at " + addr + " refused the request.", Fix: "look at the log of 'tuios server' on the server.", Err: err}
		if clean != "" {
			d.Extra = []string{"The server says: " + clean}
		}
		return d
	case clean != reason:
		return &diagnosticError{What: clean, Err: err}
	}
	return err
}

func explainRemoteDialError(name string, err error) error {
	if _, ok := errors.AsType[*session.ProtocolMismatchError](err); ok {
		return &diagnosticError{
			What: "tuios on " + name + " and tuios on this machine are different versions, and they cannot work together.",
			Fix:  "install the same version of tuios on the two machines.",
			Err:  err,
		}
	}
	return &diagnosticError{
		What: "Could not attach to " + name + ": " + trplink.CleanReason(err.Error()) + ".",
		Fix:  "look at the log of 'tuios server' on the server. Then " + runAgain,
		Err:  err,
	}
}
