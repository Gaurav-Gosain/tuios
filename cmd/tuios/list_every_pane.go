package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const maxListText = 200

const listCallTimeout = 5 * time.Second

type listedPane struct {
	Host                string          `json:"host,omitempty"`
	Untrusted           bool            `json:"untrusted,omitempty"`
	Session             string          `json:"session"`
	Workspace           int             `json:"workspace"`
	WorkspaceNm         string          `json:"workspace_name,omitempty"`
	WindowID            string          `json:"window_id"`
	Name                string          `json:"name"`
	Title               string          `json:"title"`
	Command             string          `json:"command,omitempty"`
	Cwd                 string          `json:"cwd,omitempty"`
	Focused             bool            `json:"focused"`
	AgentState          string          `json:"agent_state,omitempty"`
	RexBlocks           []string        `json:"rex_blocks,omitempty"`
	PID                 int             `json:"pid,omitempty"`
	TTY                 string          `json:"tty,omitempty"`
	ForegroundState     string          `json:"foreground_state,omitempty"`
	ForegroundPGID      int             `json:"foreground_process_group_id,omitempty"`
	ForegroundProcesses json.RawMessage `json:"foreground_processes,omitempty"`
	Text                []string        `json:"text,omitempty"`
	TextError           string          `json:"text_error,omitempty"`
}

type listError struct {
	Host    string `json:"host,omitempty"`
	Session string `json:"session,omitempty"`
	Error   string `json:"error"`
}

func runListAllWindows(sessionName string, all, allHosts, foreground bool, text int, jsonOutput bool) error {
	if text < 0 || text > maxListText {
		return errfmt.Errorf("--text takes a number of lines from 0 to %d", maxListText)
	}
	if sessionName != "" && (all || allHosts) {
		return errfmt.Errorf("--session names one session, so it cannot be used with --all or --all-hosts")
	}
	var panes []listedPane
	var errs []listError

	if !all && !allHosts {
		t, err := dialSessionTarget(sessionName)
		if err != nil {
			return err
		}
		conn := &listConn{c: t.client, dial: func() (*session.VerbClient, error) {
			t, err := dialSessionTarget(sessionName)
			if err != nil {
				return nil, err
			}
			return t.client, nil
		}}
		defer conn.Close()
		p, e := listSessionPanes(conn, t.host, []string{t.session}, foreground, text)
		panes, errs = append(panes, p...), append(errs, e...)
		return printListedPanes(panes, errs, text, jsonOutput)
	}

	client, err := dialVerb()
	if err != nil {
		return err
	}
	conn := &listConn{c: client, dial: dialVerb}
	defer conn.Close()
	names, err := listSessionNames(conn)
	if err != nil {
		errs = append(errs, listError{Error: explainVerbError("list-sessions", err).Error()})
		names = []string{""}
	}
	p, e := listSessionPanes(conn, "", names, foreground, text)
	panes, errs = append(panes, p...), append(errs, e...)

	if allHosts {
		raw, err := conn.CallWithTimeout("list-host-sessions", nil, listCallTimeout)
		if err != nil {
			errs = append(errs, listError{Error: explainVerbError("list-host-sessions", err).Error()})
		} else {
			var res struct {
				Hosts []hostSessionsEntry `json:"hosts"`
			}
			if jsonx.Unmarshal(raw, &res) == nil {
				hostPanes, hostErrs := make([][]listedPane, len(res.Hosts)), make([][]listError, len(res.Hosts))
				var wg sync.WaitGroup
				for i, h := range res.Hosts {
					if h.Host == federation.LocalHostName {
						continue
					}
					if h.Error != "" || h.Stale {
						hostErrs[i] = []listError{{Host: h.Host, Error: hostTrouble(h.Status, h.Reason)}}
						continue
					}
					wg.Go(func() {
						hc := &listConn{dial: func() (*session.VerbClient, error) {
							c, _, err := session.DialVerbClientThroughHost(h.Host, version)
							return c, err
						}}
						defer hc.Close()
						names := make([]string, len(h.Sessions))
						for j, s := range h.Sessions {
							names[j] = s.Name
						}
						hostPanes[i], hostErrs[i] = listSessionPanes(hc, h.Host, names, foreground, text)
					})
				}
				wg.Wait()
				for i := range res.Hosts {
					panes, errs = append(panes, hostPanes[i]...), append(errs, hostErrs[i]...)
				}
			}
		}
	}
	return printListedPanes(panes, errs, text, jsonOutput)
}

type listConn struct {
	c    *session.VerbClient
	dial func() (*session.VerbClient, error)
}

func (l *listConn) CallWithTimeout(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	if l.c == nil {
		c, err := l.dial()
		if err != nil {
			return nil, err
		}
		l.c = c
	}
	raw, err := l.c.CallWithTimeout(verb, params, timeout)
	if err != nil {
		if _, answered := errors.AsType[*session.VerbCallError](err); !answered {
			_ = l.c.Close()
			l.c = nil
		}
	}
	return raw, err
}

func (l *listConn) callEach(verb string, params []map[string]any, answer func(i int, raw json.RawMessage, err error)) {
	for i := 0; i < len(params); {
		if l.c == nil {
			raw, err := l.CallWithTimeout(verb, params[i], listCallTimeout)
			answer(i, raw, err)
			i++
			continue
		}
		for _, a := range l.c.CallTogether(verb, params[i:], listCallTimeout) {
			if session.VerbErrCode(a.Err) == session.ErrVerbUpgradeTryAgain {
				l.Close()
				a.Result, a.Err = l.CallWithTimeout(verb, params[i], listCallTimeout)
				answer(i, a.Result, a.Err)
				i++
				break
			}
			if _, answered := errors.AsType[*session.VerbCallError](a.Err); a.Err != nil && !answered {
				l.Close()
			}
			answer(i, a.Result, a.Err)
			i++
		}
	}
}

func (l *listConn) Close() {
	if l.c != nil {
		_ = l.c.Close()
		l.c = nil
	}
}

func listSessionNames(client *listConn) ([]string, error) {
	raw, err := client.CallWithTimeout("list-sessions", nil, listCallTimeout)
	if err != nil {
		return nil, err
	}
	var res struct {
		Sessions []struct {
			Name string `json:"name"`
		} `json:"sessions"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, errfmt.Errorf("failed to parse list-sessions: %w", err)
	}
	names := make([]string, 0, len(res.Sessions))
	for _, s := range res.Sessions {
		names = append(names, s.Name)
	}
	return names, nil
}

type listedWindow struct {
	ID         string   `json:"window_id"`
	Display    string   `json:"display_name"`
	Title      string   `json:"title"`
	Cwd        string   `json:"cwd"`
	Command    string   `json:"foreground_cmd"`
	Workspace  int      `json:"workspace"`
	Scratch    bool     `json:"scratch"`
	AgentState string   `json:"agent_state"`
	RexBlocks  []string `json:"rex_blocks"`
	PID        int      `json:"pid"`
	TTY        string   `json:"tty"`

	ForegroundState     string          `json:"foreground_state"`
	ForegroundPGID      int             `json:"foreground_process_group_id"`
	ForegroundProcesses json.RawMessage `json:"foreground_processes"`
}

type listedSession struct {
	Session string         `json:"session_name"`
	Focused string         `json:"focused_window_id"`
	Windows []listedWindow `json:"windows"`
}

func listSessionPanes(client *listConn, host string, names []string, foreground bool, text int) ([]listedPane, []listError) {
	var errs []listError
	var lists []listedSession
	asks := make([]map[string]any, len(names))
	for i, name := range names {
		asks[i] = map[string]any{"session": name}
		if foreground {
			asks[i]["foreground"] = true
		}
	}
	client.callEach("list-windows", asks, func(i int, raw json.RawMessage, err error) {
		if err != nil {
			errs = append(errs, listError{Host: host, Session: names[i], Error: explainVerbError("list-windows", err).Error()})
			return
		}
		var list listedSession
		if err := jsonx.Unmarshal(raw, &list); err != nil {
			errs = append(errs, listError{Host: host, Session: names[i], Error: "could not read the window list"})
			return
		}
		list.Session = cmp.Or(list.Session, names[i])
		lists = append(lists, list)
	})
	asks = make([]map[string]any, len(lists))
	for i, list := range lists {
		asks[i] = map[string]any{"session": list.Session}
	}
	var out []listedPane
	client.callEach("session-info", asks, func(i int, raw json.RawMessage, err error) {
		wsNames, name := map[int]string{}, ""
		if err == nil {
			wsNames, name = listWorkspaceNames(raw)
		}
		out = append(out, lists[i].panes(host, cmp.Or(name, lists[i].Session), wsNames)...)
	})
	if text > 0 {
		asks = make([]map[string]any, len(out))
		for i, p := range out {
			asks[i] = map[string]any{"session": p.Session, "window": p.WindowID, "source": "recent", "lines": text}
		}
		client.callEach("capture-pane", asks, func(i int, raw json.RawMessage, err error) {
			out[i].Text, out[i].TextError = listPaneText(raw, err, text)
		})
	}
	return out, errs
}

func (list listedSession) panes(host, name string, wsNames map[int]string) []listedPane {
	out := make([]listedPane, 0, len(list.Windows))
	for _, w := range list.Windows {
		if w.Scratch {
			continue
		}
		state := w.AgentState
		if state == "none" {
			state = ""
		}
		out = append(out, listedPane{
			Host: host, Untrusted: host != "", Session: name,
			Workspace: w.Workspace, WorkspaceNm: wsNames[w.Workspace],
			WindowID: w.ID, Name: w.Display, Title: w.Title, Command: w.Command, Cwd: w.Cwd,
			Focused: w.ID == list.Focused, AgentState: state, RexBlocks: w.RexBlocks,
			PID: w.PID, TTY: w.TTY,
			ForegroundState: w.ForegroundState, ForegroundPGID: w.ForegroundPGID, ForegroundProcesses: w.ForegroundProcesses,
		})
	}
	return out
}

func listWorkspaceNames(raw json.RawMessage) (map[int]string, string) {
	out := map[int]string{}
	var info struct {
		Name  string            `json:"session_name"`
		Names map[string]string `json:"workspace_names"`
	}
	if jsonx.Unmarshal(raw, &info) != nil {
		return out, ""
	}
	for k, v := range info.Names {
		if n, err := strconv.Atoi(k); err == nil {
			out[n] = v
		}
	}
	return out, info.Name
}

func listPaneText(raw json.RawMessage, err error, lines int) ([]string, string) {
	if err != nil {
		return nil, explainVerbError("capture-pane", err).Error()
	}
	var res struct {
		Content string `json:"content"`
	}
	if jsonx.Unmarshal(raw, &res) != nil {
		return nil, "could not read the capture"
	}
	out := strings.Split(ansi.Strip(res.Content), "\n")
	for i, l := range out {
		out[i] = strings.TrimRight(l, " \r")
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if len(out) > lines {
		out = out[len(out)-lines:]
	}
	return out, ""
}

func printListedPanes(panes []listedPane, errs []listError, text int, jsonOutput bool) error {
	if jsonOutput {
		if panes == nil {
			panes = []listedPane{}
		}
		out := map[string]any{"success": true, "total": len(panes), "panes": panes}
		if len(errs) > 0 {
			out["errors"] = errs
		}
		outputJSON(out)
		return nil
	}
	for _, e := range errs {
		where := plainLine(e.Session)
		if e.Host != "" {
			where = plainLine(e.Host) + ":" + where
		}
		if where != "" {
			where += ": "
		}
		fmt.Printf("%s%s\n", where, plainLine(e.Error))
	}
	if len(panes) == 0 {
		fmt.Println("No panes.")
		return nil
	}
	for _, p := range panes {
		where := plainLine(p.Session)
		if p.Host != "" {
			where = plainLine(p.Host) + ":" + where
		}
		ws := strconv.Itoa(p.Workspace)
		if p.WorkspaceNm != "" {
			ws += " " + plainLine(p.WorkspaceNm)
		}
		mark := " "
		if p.Focused {
			mark = "*"
		}
		fmt.Printf("%s %-20s %-10s %-24s %-12s %s\n", mark, where, ws, plainLine(p.Name), plainLine(p.Command), plainLine(p.Cwd))
		if text == 0 {
			continue
		}
		if p.TextError != "" {
			fmt.Printf("    (%s)\n", plainLine(p.TextError))
		}
		if len(p.Text) == 0 {
			continue
		}
		body := plainText(strings.Join(p.Text, "\n"))
		if p.Host != "" {
			fmt.Println(session.UntrustedFence("pane "+plainLine(p.Name)+" on "+plainLine(p.Host), body))
			continue
		}
		for l := range strings.SplitSeq(body, "\n") {
			fmt.Printf("    │ %s\n", l)
		}
	}
	return nil
}
