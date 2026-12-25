package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

const askPendingStatus = 2

type askHumanResult struct {
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
	Answer    string `json:"answer"`
}

type askHumanOptions struct {
	session, window, requestID string
	question                   string
	options                    []string
	timeout                    int
	noWait, jsonOut            bool
}

func runAskHuman(o askHumanOptions) error {
	params := map[string]any{"session": o.session}
	if o.window != "" {
		params["window"] = o.window
	}
	if o.requestID != "" {
		params["request_id"] = o.requestID
	} else {
		params["question"] = o.question
		params["options"] = o.options
	}
	if o.timeout > 0 {
		params["timeout"] = o.timeout
	}
	if o.noWait {
		params["wait"] = false
	}
	client, err := dialVerb()
	if err != nil {
		return reportVerbError(err, o.jsonOut)
	}
	defer func() { _ = client.Close() }()
	wait := session.MaxAskWait
	if o.timeout > 0 {
		wait = time.Duration(o.timeout) * time.Millisecond
	}
	raw, err := client.CallWithTimeout("ask-human", params, wait+15*time.Second)
	if err != nil {
		if o.jsonOut {
			return reportVerbError(err, true)
		}
		return explainVerbError("ask-human", err)
	}
	if o.jsonOut {
		return printVerbResult(raw, true)
	}
	return printAskHuman(os.Stdout, os.Stderr, raw)
}

func printAskHuman(out, errs io.Writer, raw json.RawMessage) error {
	var res askHumanResult
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	switch res.Status {
	case "answered":
		fmt.Fprintln(out, res.Answer)
		return nil
	case "pending":
		fmt.Fprintf(errs, "No answer yet. The question stays in the Inbox. Come back with: tuios ask-human --request-id %s\n", res.RequestID)
		return &statusError{code: askPendingStatus}
	default:
		fmt.Fprintf(errs, "The question ended without an answer: %s\n", strings.ReplaceAll(res.Status, "_", " "))
		return &statusError{code: 1}
	}
}

func newAskHumanCommand() *cobra.Command {
	var o askHumanOptions
	cmd := &cobra.Command{
		Use:   "ask-human <question> -o <answer> [-o <answer>...]",
		Short: "Ask the person a question and print their answer",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) == 1 {
				o.question = args[0]
			}
			if o.requestID == "" && (o.question == "" || len(o.options) == 0) {
				return errfmt.Errorf("ask-human needs a question and at least one -o answer, e.g. tuios ask-human 'Deploy?' -o yes -o no")
			}
			return runAskHuman(o)
		},
	}
	addSessionFlag(cmd, &o.session)
	addWindowFlag(cmd, &o.window, "The pane asking, where a late answer is mailed (default: your own pane)")
	cmd.Flags().StringArrayVarP(&o.options, "option", "o", nil, "An answer the person can pick. Give 1 to 9")
	cmd.Flags().IntVar(&o.timeout, "timeout", 0, "Milliseconds to wait for the answer (default: agents.ask_wait_seconds, at most one hour)")
	cmd.Flags().BoolVar(&o.noWait, "no-wait", false, "Ask and return at once. The answer arrives as mail")
	cmd.Flags().StringVar(&o.requestID, "request-id", "", "Come back for a question already asked")
	addJSONFlag(cmd, &o.jsonOut)
	return cmd
}
