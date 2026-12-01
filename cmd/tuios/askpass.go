package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func isAskpassName(arg0 string) bool {
	return strings.TrimSuffix(filepath.Base(arg0), ".exe") == session.AskpassLinkName
}

const askpassWait = 5*time.Minute + 15*time.Second

func runAsAskpass(args []string) int {
	prompt := strings.Join(args, " ")
	kind := os.Getenv("SSH_ASKPASS_PROMPT")
	noInbox := os.Getenv("GIT_TERMINAL_PROMPT") == "0"
	tty, onTerminal := foregroundTerminal()
	if onTerminal {
		defer func() { _ = tty.Close() }()
	}
	why := ""
	switch {
	case onTerminal && (kind == "none" || kind == "confirm"):
		return askpassOnTerminal(tty, prompt, kind)
	case kind == "none":
		return 0
	case kind == "confirm":
		why = "the Inbox cannot ask a yes or no question yet"
	case noInbox && !onTerminal:
		why = "GIT_TERMINAL_PROMPT=0 is set"
	default:
		secret, status, err := askpassDaemon(prompt, onTerminal, noInbox)
		switch {
		case err == nil && status == "answered":
			return askpassPrint(secret)
		case onTerminal && (err != nil || status == "terminal"):
			return askpassOnTerminal(tty, prompt, kind)
		case err != nil:
			why = err.Error()
		case status == "no_inbox":
			why = "GIT_TERMINAL_PROMPT=0 is set"
		default:
			why = "the prompt ended with no answer: " + strings.ReplaceAll(status, "_", " ")
		}
	}
	fmt.Fprintln(os.Stderr, "tuios: nothing was asked or sent, because "+why+". Run the command in a terminal to answer it there.")
	return 1
}

func askpassDaemon(prompt string, terminal, noInbox bool) ([]byte, string, error) {
	sock := os.Getenv(envvars.Socket)
	if sock == "" {
		return nil, "", errors.New("no tuios daemon runs this pane")
	}
	client, err := session.DialVerbClientAt(sock, "")
	if err != nil {
		return nil, "", errfmt.Errorf("the tuios daemon does not answer (%w)", err)
	}
	defer func() { _ = client.Close() }()
	raw, err := client.CallWithTimeout("askpass", map[string]any{"prompt": prompt, "terminal": terminal, "no_inbox": noInbox}, askpassWait)
	if err != nil {
		return nil, "", errfmt.Errorf("the prompt could not be shown (%w)", err)
	}
	var res struct {
		Status string `json:"status"`
		Secret []byte `json:"secret"`
	}
	err = jsonx.Unmarshal(raw, &res)
	clear(raw)
	if err != nil || res.Status != "answered" {
		clear(res.Secret)
		return nil, res.Status, err
	}
	return res.Secret, res.Status, nil
}

func askpassPrint(answer []byte) int {
	out := append(answer, '\n')
	_, err := os.Stdout.Write(out)
	clear(out)
	clear(answer)
	if err != nil {
		return 1
	}
	return 0
}

func askpassOnTerminal(tty *os.File, prompt, kind string) int {
	lower := strings.ToLower(prompt)
	switch {
	case kind == "none":
		_, _ = tty.WriteString(prompt + "\n")
		return 0
	case kind == "confirm" && !strings.Contains(lower, "yes/no"):
		prompt += " (yes/no) "
	}
	if _, err := tty.WriteString(prompt); err != nil {
		return 1
	}
	if kind == "confirm" || strings.Contains(lower, "yes/no") || strings.HasPrefix(lower, "username") {
		line, _ := bufio.NewReader(tty).ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if kind != "confirm" {
			return askpassPrint([]byte(line))
		}
		if answer := strings.ToLower(strings.TrimSpace(line)); answer == "yes" || answer == "y" {
			return 0
		}
		return 1
	}
	secret, err := readHidden(tty)
	_, _ = tty.WriteString("\n")
	if err != nil {
		return 1
	}
	return askpassPrint(secret)
}
