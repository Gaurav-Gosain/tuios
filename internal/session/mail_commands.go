package session

import (
	"slices"
	"strings"
)

const (
	harnessClaude   = "claude-code"
	mailSendCommand = "tuios send-agent-message"
)

func mailReadCommands(session, window string) []string {
	read := mailReadCommand(session, window)
	return []string{read, strings.TrimSuffix(read, " --unread")}
}

func withMailCommands(hid string, argv []string, session, window string) []string {
	if len(argv) == 0 || hid != harnessClaude {
		return argv
	}
	at := modeArgsAt(argv)
	var rules []string
	for _, c := range mailReadCommands(session, window) {
		rules = append(rules, "Bash("+c+")")
	}
	rules = append(rules, "Bash("+mailSendCommand+" *)")
	return slices.Concat(argv[:at], []string{"--allowedTools=" + strings.Join(rules, ",")}, argv[at:])
}
