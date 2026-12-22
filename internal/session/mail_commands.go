package session

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	harnessClaude      = "claude-code"
	harnessAntigravity = "antigravity"
	mailSendCommand    = "tuios send-agent-message"
)

func mailReadCommands(session, window string) []string {
	read := mailReadCommand(session, window)
	return []string{read, strings.TrimSuffix(read, " --unread")}
}

func withMailCommands(hid string, argv []string, session, window string) []string {
	if len(argv) == 0 {
		return argv
	}
	at := modeArgsAt(argv)
	switch hid {
	case harnessClaude:
		var rules []string
		for _, c := range mailReadCommands(session, window) {
			rules = append(rules, "Bash("+c+")")
		}
		rules = append(rules, "Bash("+mailSendCommand+" *)")
		return slices.Concat(argv[:at], []string{"--allowedTools=" + strings.Join(rules, ",")}, argv[at:])
	case harnessAntigravity:
		var rules []string
		for _, c := range mailReadCommands(session, window) {
			rules = append(rules, "command(regex:^"+regexp.QuoteMeta(c)+"$)")
		}
		return withAntigravityRules(argv, at, append(rules, "command("+mailSendCommand+")"))
	}
	return argv
}

func withAntigravityRules(argv []string, at int, rules []string) []string {
	const flag = "--settings"
	out := slices.Clone(argv)
	for i := at; i < len(out) && out[i] != "--"; i++ {
		if v, ok := strings.CutPrefix(out[i], flag+"="); ok {
			if merged, ok := mergeAllowRules(v, rules); ok {
				out[i] = flag + "=" + merged
			}
			return out
		}
		if out[i] == flag {
			if i+1 < len(out) {
				if merged, ok := mergeAllowRules(out[i+1], rules); ok {
					out[i+1] = merged
				}
			}
			return out
		}
	}
	merged, ok := mergeAllowRules("{}", rules)
	if !ok {
		return argv
	}
	return slices.Concat(argv[:at], []string{flag, merged}, argv[at:])
}

func mergeAllowRules(settings string, rules []string) (string, bool) {
	var all, perms map[string]json.RawMessage
	var allow []json.RawMessage
	if jsonx.Unmarshal([]byte(settings), &all) != nil || all == nil {
		return "", false
	}
	if raw, ok := all["permissions"]; ok && jsonx.Unmarshal(raw, &perms) != nil {
		return "", false
	}
	if perms == nil {
		perms = map[string]json.RawMessage{}
	}
	if raw, ok := perms["allow"]; ok && jsonx.Unmarshal(raw, &allow) != nil {
		return "", false
	}
	for _, r := range rules {
		raw, err := jsonx.Marshal(r)
		if err != nil {
			return "", false
		}
		allow = append(allow, raw)
	}
	var err error
	if perms["allow"], err = jsonx.Marshal(allow); err != nil {
		return "", false
	}
	if all["permissions"], err = jsonx.Marshal(perms); err != nil {
		return "", false
	}
	out, err := jsonx.Marshal(all)
	return string(out), err == nil
}
