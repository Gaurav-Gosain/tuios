package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

type waitChoice struct {
	label  string
	params map[string]any
}

func waitChoices(cmd *cobra.Command, args []string) ([]waitChoice, error) {
	flags := cmd.Flags()
	sess, _ := flags.GetString("session")
	window, _ := flags.GetString("window")
	host, sess, window, err := resolveTarget(sess, window)
	if err != nil {
		return nil, err
	}
	if host != "" {
		return nil, errors.New("run wait-for any on the machine that owns the session")
	}
	pattern, _ := flags.GetString("pattern")
	commandID, _ := flags.GetString("command-id")
	usedID := false
	var choices []waitChoice
	var acrossSessions, usesSession, usesWindow bool
	for len(args) > 0 {
		name := args[0]
		args = args[1:]
		label := name
		params := map[string]any{"condition": name}
		switch name {
		case "pid", "file", "file-changed", "hold-released":
			if len(args) == 0 || args[0] == "" {
				return nil, errfmt.Errorf("give an argument after %s", name)
			}
			arg := args[0]
			args = args[1:]
			label += " " + arg
			switch name {
			case "pid":
				pid, err := strconv.Atoi(arg)
				if err != nil || pid <= 0 {
					return nil, errfmt.Errorf("give a process ID above 0 instead of %q", arg)
				}
				params["pid"] = pid
			case "hold-released":
				params["name"] = arg
			default:
				path, err := filepath.Abs(arg)
				if err != nil {
					return nil, err
				}
				params["path"] = path
				if name == "file" {
					params["pattern"] = pattern
				}
			}
		case "mail":
			id := os.Getenv(envvars.PaneID)
			if id == "" {
				return nil, errors.New("run mail inside a pane or use agent-message with --window")
			}
			params["condition"], params["window"], params["session"] = "agent-message", id, os.Getenv(envvars.Session)
			params["thread"], _ = flags.GetUint64("thread")
		default:
			if name == "any" || !slices.Contains(session.WaitConditionNames, name) {
				return nil, errfmt.Errorf("unknown condition %q. Run tuios wait-for --help", name)
			}
			params["session"], params["window"] = sess, window
			switch name {
			case "agent-message":
				params["thread"], _ = flags.GetUint64("thread")
			case "agent-state":
				params["select"], _ = flags.GetString("select")
				params["every"], _ = flags.GetBool("every")
				params["until"], _ = flags.GetString("until")
				params["any_session"], _ = flags.GetBool("any-session")
				if params["select"] != "" || params["any_session"] == true {
					acrossSessions = true
					delete(params, "session")
					delete(params, "window")
				}
			case "window-output":
				params["pattern"] = pattern
				params["new"], _ = flags.GetBool("new")
			case "window-idle":
				params["idle"], _ = flags.GetInt("idle")
			case "command-finished":
				if commandID != "" {
					params["command_id"] = commandID
					usedID = true
				}
				if flags.Changed("command-seq") {
					params["command_seq"], _ = flags.GetUint64("command-seq")
				}
			}
			if _, ok := params["session"]; ok {
				usesSession = true
				usesWindow = usesWindow || name != "session-exists"
			}
		}
		choices = append(choices, waitChoice{label, params})
	}
	if commandID != "" && !usedID {
		return nil, errors.New("use --command-id with command-finished")
	}
	if len(choices) < 2 || len(choices) > 32 {
		return nil, errors.New("give 2 to 32 conditions after any")
	}
	if acrossSessions && sess != "" && !usesSession {
		return nil, errors.New("no condition uses the specified session. Remove --session or include the session in --select")
	}
	if acrossSessions && window != "" && !usesWindow {
		return nil, errors.New("no condition uses the specified window. Remove --window or include the window in --select")
	}
	return choices, nil
}

func runWaitAny(cmd *cobra.Command, args []string, timeout int, jsonOut bool) error {
	choices, err := waitChoices(cmd, args)
	if err != nil {
		return err
	}
	conditions := make([]map[string]any, len(choices))
	for i, c := range choices {
		conditions[i] = c.params
	}
	raw, err := waitAnyReply(conditions, timeout, session.DialVerbClientUntil)
	if err != nil {
		return reportVerbError(explainVerbError("wait-for", err), jsonOut)
	}
	if jsonOut {
		return printVerbResult(raw, true)
	}
	line, err := waitAnyLine(raw, choices)
	if err != nil {
		return err
	}
	fmt.Println(line)
	return nil
}

func waitAnyLine(raw json.RawMessage, choices []waitChoice) (string, error) {
	type pane struct {
		Window string `json:"window"`
		Name   string `json:"name"`
		State  string `json:"state"`
	}
	var result struct {
		pane
		Index    int    `json:"index"`
		Panes    []pane `json:"panes"`
		From     string `json:"from"`
		FromName string `json:"from_name"`
	}
	if err := jsonx.Unmarshal(raw, &result); err != nil {
		return "", err
	}
	if result.Index < 0 || result.Index >= len(choices) {
		return "", errors.New("the daemon returned an invalid condition index")
	}
	line := choices[result.Index].label
	switch line {
	case "agent-state":
		if len(result.Panes) == 0 {
			result.Panes = []pane{result.pane}
		}
		var agents []string
		for _, p := range result.Panes {
			agents = append(agents, session.MailSender(p.Window, p.Name)+" "+p.State)
		}
		line += " " + strings.Join(agents, ", ")
	case "mail", "agent-message":
		line += " from " + session.MailSender(result.From, result.FromName)
	}
	return plainLine(line), nil
}

func localWait(params map[string]any, timeout int, jsonOut bool) (json.RawMessage, error) {
	raw, err := waitAnyReply([]map[string]any{params}, timeout, session.DialVerbClientUntil)
	if err != nil {
		return nil, reportVerbError(explainVerbError("wait-for", err), jsonOut)
	}
	return raw, nil
}

func pinWaitIdentity(params map[string]any) {
	if connectedRemote != "" || params["after"] != nil {
		return
	}
	switch params["condition"] {
	case "pid":
		if stamp := session.WaitPIDStamp(params["pid"].(int)); stamp != "" {
			params["after"] = stamp
		}
	case "file-changed":
		path := params["path"].(string)
		info, err := os.Stat(path)
		if err == nil || os.IsNotExist(err) {
			params["after"] = session.WaitFileStampAt(path, info)
		}
	}
}

func waitAnyReply(conditions []map[string]any, timeout int, dial func(string, time.Time) (*session.VerbClient, error)) (json.RawMessage, error) {
	if timeout == 0 {
		timeout = 30000
	}
	if timeout < 0 || timeout > 86400000 {
		return nil, errors.New("give a timeout from 1 to 86400000 milliseconds")
	}
	end := time.Now().Add(time.Duration(timeout) * time.Millisecond)
	params := map[string]any{"condition": "any", "conditions": conditions}
	for _, condition := range conditions {
		pinWaitIdentity(condition)
	}
	if len(conditions) == 1 {
		params = conditions[0]
	}
	delay := 25 * time.Millisecond
	for retry := false; time.Now().Before(end); retry = true {
		client, err := dial(version, end)
		if err == nil {
			client.SetRedial(nil)
			left := time.Until(end)
			params["timeout"] = max(1, left.Milliseconds())
			raw, callErr := client.CallWithTimeout("wait-for", params, left+time.Second)
			_ = client.Close()
			code := session.VerbErrCode(callErr)
			if e, ok := errors.AsType[*session.VerbCallError](callErr); ok && code == session.ErrVerbInvalidParams && e.Hint != nil &&
				(e.Hint.Param == "conditions" || e.Hint.Param == "after" || e.Hint.Param == "command_id") && strings.Contains(e.Message, "has no parameter") {
				return nil, &session.VerbCallError{Code: code, Message: "The older daemon cannot run this wait. Upgrade the daemon, then try again: tuios daemon upgrade"}
			}
			if !daemonclient.VerbReplyLost(callErr) && !session.VerbNotSent(callErr) && code != session.ErrVerbDaemonUpgrading &&
				!(code == session.ErrVerbInternal && strings.Contains(callErr.Error(), "daemon is shutting down")) {
				return raw, callErr
			}
		} else if !retry && !session.VerbNotSent(err) && !daemonclient.VerbReplyLost(err) {
			return nil, explainDialError(err)
		}
		time.Sleep(min(delay, time.Until(end)))
		delay = min(2*delay, time.Second)
	}
	return nil, &session.VerbCallError{Code: session.ErrVerbTimeout, Message: "The wait timed out while the daemon was unavailable. Check the daemon and try again"}
}
