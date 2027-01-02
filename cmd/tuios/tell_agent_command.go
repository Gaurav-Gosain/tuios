package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
)

const (
	answerExitNotYet = 2
	answerExitLook   = 3
	answerExitEnded  = 4
)

const tellAgentTimeout = 60000

func newTellAgentCommand() *cobra.Command {
	var sessionName, requestID string
	var timeout int
	var jsonOutput, now bool
	cmd := &cobra.Command{
		Use:   "tell-agent PANE TEXT...",
		Short: "Send a task or correct a running turn",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			if now {
				return sendTurnRequest("steer-agent", sessionName, args[0], map[string]any{"text": strings.Join(args[1:], " ")}, jsonOutput)
			}
			if timeout < 1 {
				return errors.New("--timeout is 1 or more milliseconds")
			}
			return runTellAgent(os.Stdout, sessionName, args[0], requestID, strings.Join(args[1:], " "), timeout, jsonOutput)
		},
	}
	addRequestID(cmd, &requestID)
	addSessionFlag(cmd, &sessionName)
	cmd.Flags().IntVar(&timeout, "timeout", tellAgentTimeout, "Milliseconds to wait until the agent takes the text")
	cmd.Flags().BoolVar(&now, "now", false, "Send a correction during the current turn without waiting for confirmation")
	cmd.MarkFlagsMutuallyExclusive("timeout", "now")
	cmd.MarkFlagsMutuallyExclusive("request-id", "now")
	addJSONFlag(cmd, &jsonOutput)
	return cmd
}

func runTellAgent(w io.Writer, sessionName, window, requestID, text string, timeout int, jsonOutput bool) error {
	if err := checkRequestID(requestID, sessionName, window); err != nil {
		return err
	}
	t, err := dialTarget(sessionName, window)
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	defer t.Close()
	raw, err := t.client.Call("read-agent", t.params(map[string]any{"window": window}))
	if err == nil && requestID == "" && agentErrored(raw) {
		if err := tellByState(w, t, window, text, timeout, jsonOutput); !errors.Is(err, errNoUntil) {
			return err
		}
	}
	if call := (*session.VerbCallError)(nil); err != nil && errors.As(err, &call) && call.Code == session.ErrVerbUnsupportedHarness {
		if requestID != "" {
			return reportVerbError(errors.New("tuios sent nothing. --request-id does not work with this agent. Send the text without it"), jsonOutput)
		}
		if err = tellByState(w, t, window, text, timeout, jsonOutput); errors.Is(err, errNoUntil) {
			return reportVerbError(err, jsonOutput)
		}
		return err
	} else if err != nil && (call == nil || call.Code != session.ErrVerbNoTranscript) {
		return reportVerbError(t.explain("read-agent", err), jsonOutput)
	}
	params := t.params(map[string]any{"window": window, "text": text})
	if requestID != "" {
		params["client_id"] = requestID
	}
	if from := senderPane(""); from != "" && t.host == "" {
		params["from"] = from
	}
	raw, err = t.client.Call("queue-prompt", params)
	if err != nil {
		return reportVerbError(t.explain("queue-prompt", err), jsonOutput)
	}
	id := promptIDOf(raw)
	var queued struct {
		Position   int  `json:"position"`
		Delivering bool `json:"delivering"`
	}
	if !jsonOutput {
		if jsonx.Unmarshal(raw, &queued) == nil && queued.Position > 0 && !queued.Delivering {
			fmt.Fprintf(os.Stderr, "Text %s is number %d in the queue. Use --now for a correction to the running turn.\n", plainLine(id), queued.Position)
		} else if isTerminal(os.Stderr) {
			fmt.Fprintf(os.Stderr, "Queued text %s. Waiting for confirmation.\n", plainLine(id))
		}
	}
	raw, res, err := callAnswer(t, window, id, tellWait(t.host, raw), timeout, false)
	if err != nil {
		if !jsonOutput {
			fmt.Fprintf(w, "The daemon queued text %s. Check the pane before you send it again.\n", plainLine(id))
		}
		return reportVerbError(t.explain("read-agent", err), jsonOutput)
	}
	code := 0
	if res.Prompt.Proof != session.PromptProofRecord {
		code = max(answerExit(res.Prompt), answerExitNotYet)
	}
	if jsonOutput {
		if err := printVerbResultOn(t, raw, true); err != nil {
			return err
		}
		return exitWith(code)
	}
	name := plainLine(firstNonEmptyText(res.Name, window)) + t.on()
	if code == 0 {
		fmt.Fprintf(w, "%s took the text %s.\n", name, plainLine(id))
		return nil
	}
	if res.Prompt.Taken || res.Prompt.Proof == session.PromptProofState {
		fmt.Fprintln(w, unconfirmedText(name, id))
		return exitWith(code)
	}
	status := answerStatus(res.Prompt) + "."
	if res.Note != "" {
		status += " " + res.Note
	}
	if code != answerExitEnded && res.Prompt.BlockedBy == "" {
		status += " Do not send the text again. Check with " + answerCommand(sessionName, window, id, false)
	}
	fmt.Fprintf(w, "%s: %s\n", name, plainLine(status))
	return exitWith(code)
}

func unconfirmedText(name, id string) string {
	return "tuios typed the text " + plainLine(id) + " into " + name + " but could not confirm that the agent took it, so check the pane before you send it again."
}

var errNoUntil = errors.New("tuios sent nothing. The tuios of that pane is too old to send a text to this agent. Upgrade it, then send the text again")

func agentErrored(raw json.RawMessage) bool {
	var now struct {
		State string `json:"state"`
	}
	return jsonx.Unmarshal(raw, &now) == nil && now.State == session.AgentStateErrored.Name()
}

func tellByState(w io.Writer, t *verbTarget, window, text string, timeout int, jsonOutput bool) error {
	params := t.params(map[string]any{"window": window, "text": text, "until": "taken", "ready_timeout": timeout, "timeout": timeout})
	if t.host != "" {
		params["from_host"] = config.ThisMachine()
	} else if from := senderPane(""); from != "" {
		params["from"] = from
	}
	stop := t.waitNotice(os.Stderr, jsonOutput)
	raw, err := t.client.CallWithTimeout("ask-agent", params, askGrace(timeout, timeout))
	stop()
	if call := (*session.VerbCallError)(nil); errors.As(err, &call) && call.Code == session.ErrVerbInvalidParams && call.Hint != nil && call.Hint.Param == "until" {
		return errNoUntil
	}
	if err != nil {
		return reportVerbError(t.explain("tell-agent", err), jsonOutput)
	}
	var res struct {
		ID     string                   `json:"id"`
		Name   string                   `json:"name"`
		Prompt *session.ReadAgentPrompt `json:"prompt"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	code := 0
	if res.Prompt != nil && !res.Prompt.Taken {
		code = answerExitLook
	}
	if jsonOutput {
		if err := printVerbResultOn(t, raw, true); err != nil {
			return err
		}
		return exitWith(code)
	}
	name := plainLine(firstNonEmptyText(res.Name, window)) + t.on()
	if code == 0 {
		fmt.Fprintf(w, "%s took the text %s.\n", name, plainLine(res.ID))
		return nil
	}
	fmt.Fprintln(w, unconfirmedText(name, res.ID))
	return exitWith(code)
}

func tellWait(host string, raw json.RawMessage) string {
	var reply struct {
		Delivering *bool `json:"delivering"`
	}
	if host != "" && jsonx.Unmarshal(raw, &reply) == nil && reply.Delivering != nil && !*reply.Delivering {
		return ""
	}
	return "taken"
}

func exitWith(code int) error {
	if code == 0 {
		return nil
	}
	return &statusError{code: code}
}

func callAnswer(t *verbTarget, window, id, wait string, timeout int, earlier bool) (json.RawMessage, session.ReadAgentResult, error) {
	var res session.ReadAgentResult
	params := map[string]any{"window": window, "answer_to": id}
	if earlier {
		params["earlier"] = true
	}
	limit := 30 * time.Second
	if wait != "" {
		params["wait"], params["timeout"] = wait, timeout
		limit += time.Duration(timeout) * time.Millisecond
	}
	raw, err := t.client.CallWithTimeout("read-agent", t.params(params), limit)
	if err != nil {
		return nil, res, err
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, res, errfmt.Errorf("failed to parse response: %w", err)
	}
	if res.Prompt == nil {
		return nil, res, errors.New("this daemon is too old for --answer-to. Upgrade it")
	}
	return raw, res, nil
}

func runReadAnswer(o readAgentOptions, w io.Writer) error {
	t, err := dialTarget(o.session, o.window)
	if err != nil {
		return reportVerbError(err, o.json)
	}
	defer t.Close()
	wait := ""
	if o.wait {
		wait = "answer"
	}
	raw, res, err := callAnswer(t, o.window, o.answerTo, wait, o.timeout, o.earlier)
	if err != nil {
		return reportVerbError(t.explain("read-agent", err), o.json)
	}
	if o.json {
		err = printVerbResultOn(t, raw, true)
	} else {
		err = printReadAgent(w, raw, t.host, false)
	}
	if err != nil {
		return err
	}
	return exitWith(answerExit(res.Prompt))
}

var answerStatuses = map[string]string{
	session.PromptAnswerQueued:   "not taken yet, it waits in the queue",
	session.PromptAnswerNotTaken: "not taken",
	session.PromptAnswerWorking:  "taken, the agent works on it",
	session.PromptAnswerAsks:     "the agent asks something",
	session.PromptAnswerAnswered: "answered",
	session.PromptAnswerStopped:  "taken, the turn stopped without an answer",
	session.PromptAnswerGone:     "gone, no answer will come",
	session.PromptAnswerUnclear:  "not proven",
}

func answerStatus(p *session.ReadAgentPrompt) string {
	s := "text " + plainLine(p.ID) + ": " + firstNonEmptyText(answerStatuses[p.Status], plainLine(p.Status))
	if p.SentAt > 0 {
		s += ", typed " + readAgentTime(p.SentAt)
	}
	return s
}

func firstNonEmptyText(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func answerExit(p *session.ReadAgentPrompt) int {
	switch p.Status {
	case session.PromptAnswerAnswered:
		return 0
	case session.PromptAnswerQueued:
		if p.Final {
			return answerExitLook
		}
		return answerExitNotYet
	case session.PromptAnswerWorking:
		return answerExitNotYet
	case session.PromptAnswerStopped, session.PromptAnswerGone:
		return answerExitEnded
	case session.PromptAnswerNotTaken:
		if !p.Final {
			return answerExitNotYet
		}
	}
	return answerExitLook
}

func promptIDOf(raw json.RawMessage) string {
	var res struct {
		ID string `json:"id"`
	}
	_ = jsonx.Unmarshal(raw, &res)
	return res.ID
}

func answerCommand(sessionName, window, id string, wait bool) string {
	line := "tuios read-agent"
	if sessionName != "" {
		line += " -s " + shquote.Word(plainLine(sessionName))
	}
	if window != "" {
		line += " -w " + shquote.Word(plainLine(window))
	}
	line += " --answer-to " + plainLine(id)
	if wait {
		line += " --wait"
	}
	return line
}

func answerHint(sessionName, window, id string, wait bool) string {
	if !strings.Contains(id, "-") {
		return ""
	}
	return "To read the answer, run:\n  " + answerCommand(sessionName, window, id, wait) + "\n"
}

func newStopTurnCommand() *cobra.Command {
	var sessionName, window string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "stop-turn -w PANE",
		Short: "Stop the current turn and wait for it to end",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return sendTurnRequest("stop-turn", sessionName, window, map[string]any{}, jsonOutput)
		},
	}
	addSessionFlag(cmd, &sessionName)
	addWindowFlag(cmd, &window)
	addJSONFlag(cmd, &jsonOutput)
	_ = cmd.MarkFlagRequired("window")
	return cmd
}

func sendTurnRequest(verb, sessionName, window string, params map[string]any, jsonOutput bool) error {
	params["window"] = window
	t, raw, err := targetVerb(verb, sessionName, window, params, jsonOutput)
	if err != nil {
		return err
	}
	if verb == "stop-turn" {
		var reply struct {
			Status string `json:"status"`
		}
		if jsonx.Unmarshal(raw, &reply) != nil || reply.Status != "stopped" {
			return reportVerbError(errors.New("the daemon did not confirm the end of the turn. Check the pane"), jsonOutput)
		}
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, true)
	}
	if verb == "stop-turn" {
		fmt.Fprintln(os.Stdout, "The turn stopped.")
	} else {
		fmt.Fprintln(os.Stdout, "Sent the correction. Check the pane for the result.")
	}
	return nil
}
