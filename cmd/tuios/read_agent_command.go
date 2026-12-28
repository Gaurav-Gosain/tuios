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

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type readAgentOptions struct {
	session string
	window  string
	list    int
	turn    string
	earlier bool
	json    bool

	answerTo string
	wait     bool
	timeout  int
}

func newReadAgentCommand() *cobra.Command {
	var o readAgentOptions
	cmd := &cobra.Command{
		Use:   "read-agent [window]",
		Short: "Read the last finished answer of an agent",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) == 1 {
				if o.window != "" && o.window != args[0] {
					return errors.New("the argument and --window name two windows. Name one")
				}
				o.window = args[0]
			}
			if c.Flags().Changed("list") && o.list < 1 {
				return errors.New("--list is 1 to 50")
			}
			switch {
			case o.earlier && o.list > 0:
				return errors.New("omit --list to read earlier messages")
			case o.answerTo != "" && (o.list > 0 || o.turn != ""):
				return errors.New("give --answer-to without --list and --turn")
			case o.answerTo == "" && (o.wait || c.Flags().Changed("timeout")):
				return errors.New("--wait and --timeout go with --answer-to")
			case o.timeout < 1:
				return errors.New("--timeout is 1 or more milliseconds")
			case o.answerTo != "":
				return runReadAnswer(o, os.Stdout)
			}
			return runReadAgent(o, os.Stdout)
		},
	}
	addSessionFlag(cmd, &o.session)
	addWindowFlag(cmd, &o.window)
	cmd.Flags().IntVar(&o.list, "list", 0, "Print the last N finished turns, one line each, 1 to 50")
	cmd.Flags().StringVar(&o.turn, "turn", "", "Print the turn with this key, as --list prints it")
	cmd.Flags().BoolVar(&o.earlier, "earlier", false, "Include earlier messages from the agent in each turn")
	cmd.Flags().StringVar(&o.answerTo, "answer-to", "", "Print the answer to the text with this ID, or what became of the text")
	cmd.Flags().BoolVar(&o.wait, "wait", false, "With --answer-to: wait for the answer")
	cmd.Flags().IntVar(&o.timeout, "timeout", 300000, "With --wait: milliseconds to wait")
	addJSONFlag(cmd, &o.json)
	return cmd
}

func runReadAgent(o readAgentOptions, w io.Writer) error {
	params := map[string]any{"window": o.window}
	if o.earlier {
		params["earlier"] = true
	}
	if o.list > 0 {
		params["list"] = o.list
	}
	if o.turn != "" {
		params["turn"] = o.turn
	}
	t, raw, err := targetVerb("read-agent", o.session, o.window, params, o.json)
	if err != nil {
		return err
	}
	if o.json {
		return printVerbResultOn(t, raw, true)
	}
	return printReadAgent(w, raw, t.host, o.list > 0)
}

func printReadAgent(w io.Writer, raw json.RawMessage, host string, list bool) error {
	var res session.ReadAgentResult
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	name := plainLine(res.Name)
	if host != "" {
		name += " on " + plainLine(host)
	}
	fmt.Fprintln(w, name+": state "+plainLine(res.State))
	printAgentWait(w, res.Wait)
	label := "finished turn"
	if res.Prompt != nil {
		fmt.Fprintln(w, answerStatus(res.Prompt))
		label = "answer to " + plainLine(res.Prompt.ID)
		if res.Prompt.Status != session.PromptAnswerAnswered {
			label = "turn of " + plainLine(res.Prompt.ID)
		}
	}
	if res.Open != nil {
		printOpenTurn(w, res, name)
	}
	if res.Later != nil {
		printFinishedTurn(w, name, "later turn", *res.Later)
	}
	if res.Note != "" {
		fmt.Fprintln(w, "note: "+plainLine(res.Note))
	}
	for len(res.Turns) > 0 {
		t := res.Turns[0]
		res.Turns = res.Turns[1:]
		if !list {
			printFinishedTurn(w, name, label, t)
			continue
		}
		fmt.Fprintf(w, "turns from %s, conversation %s\n", plainLine(t.Harness), plainLine(t.Conversation))
		rows := []string{readAgentRow(t)}
		for len(res.Turns) > 0 && res.Turns[0].Harness == t.Harness && res.Turns[0].Conversation == t.Conversation {
			rows = append(rows, readAgentRow(res.Turns[0]))
			res.Turns = res.Turns[1:]
		}
		fmt.Fprintln(w, session.UntrustedFence("agent "+name, strings.Join(rows, "\n")))
	}
	return nil
}

func printFinishedTurn(w io.Writer, name, label string, t session.ReadAgentTurn) {
	fmt.Fprintf(w, "%s from %s, conversation %s, %s\n", label, plainLine(t.Harness), plainLine(t.Conversation), readAgentEnd(t))
	body := readAgentContext(t)
	if t.CutChars > 0 {
		body = append(body, fmt.Sprintf("[cut: %d characters are left out before this]", t.CutChars))
	}
	if t.End == "answered" && t.Answer != "" {
		body = append(body, "", strings.TrimRight(plainText(t.Answer), "\n"))
	}
	fmt.Fprintln(w, session.UntrustedFence("agent "+name, strings.Join(body, "\n")))
}

func readAgentContext(t session.ReadAgentTurn) []string {
	var lines []string
	label := "question: "
	if t.Started != "" {
		lines = append(lines, "started by: "+plainLine(t.Started))
		label = "last question: "
	}
	if t.Unsure {
		lines = append(lines, "tuios is not sure how this turn began.")
	}
	question := plainLine(t.Question)
	if question == "" {
		question = "not known"
	}
	lines = append(lines, label+question)
	if t.Continued {
		lines = append(lines, "continued after a compaction")
	}
	if t.Detail != "" {
		lines = append(lines, "detail: "+plainLine(t.Detail))
	}
	for _, text := range t.Earlier {
		lines = append(lines, "earlier message: "+strings.TrimRight(plainText(text), "\n"))
	}
	return lines
}

func printOpenTurn(w io.Writer, res session.ReadAgentResult, name string) {
	t := res.Open
	line := "no final message yet, not an answer"
	if res.State == "working" {
		line = "still working, not an answer"
	}
	if t.AskedAt > 0 {
		line += ". The turn began " + readAgentTime(t.AskedAt)
	} else {
		line += ". The turn began before the part of the conversation that tuios read"
	}
	if t.SaidAt > 0 {
		line += ". The agent last said something " + readAgentTime(t.SaidAt)
	}
	fmt.Fprintln(w, line)
	body := strings.Join(readAgentContext(*t), "\n")
	if t.Said != "" {
		body += "\nlast said: " + strings.TrimRight(plainText(t.Said), "\n")
	}
	fmt.Fprintln(w, session.UntrustedFence("agent "+name, body))
}

func readAgentTime(ms int64) string { return time.UnixMilli(ms).Format("2006-01-02 15:04:05") }

var readAgentEnds = map[string]string{
	"":           "open, no final answer yet",
	"answered":   "answered",
	"stopped":    "stopped, no answer",
	"compacted":  "broken off by a compaction, no answer",
	"length":     "cut off by the length limit",
	"not-sure":   "tuios is not sure how this turn ended",
	"failed":     "failed, no answer",
	"no-message": "ended without a final message",
}

func readAgentEnd(t session.ReadAgentTurn) string {
	s := readAgentEnds[t.End]
	if t.EndedAt > 0 {
		s += " " + readAgentTime(t.EndedAt)
	}
	return s
}

func readAgentRow(t session.ReadAgentTurn) string {
	return plainLine(t.Key) + "  " + readAgentEnd(t) + "  " + strings.Join(readAgentContext(t), "  ")
}
