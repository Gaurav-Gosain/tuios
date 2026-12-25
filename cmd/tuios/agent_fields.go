package main

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type agentFields map[string]bool

func parseAgentFields(value string, jsonOutput bool) (agentFields, error) {
	if !jsonOutput {
		return nil, errors.New("Use --json with --fields")
	}
	known := strings.Fields(`session window_id name state last_state last_heard_at reason quiet message
		agent_state_at source harness_id foreground cwd workspace focused unread seen ready blocked_by
		waits_on needs_you confidence identity evidence_age_ms completion_seq finished_unread
		agent_session_id meta context limit_resets group protocol queued draft_held settled subagents
		subagent_list program_status exited host_ended started_by link_lead parent root depth role delegation limited`)
	fields := agentFields{}
	for part := range strings.SplitSeq(value, ",") {
		name := strings.TrimSpace(part)
		if !slices.Contains(known, name) {
			return nil, errfmt.Errorf("unknown agent field %q. Use field names from tuios list-agents --json", name)
		}
		fields[name] = true
	}
	return fields, nil
}

// Keep the envelope, including selector confirmation and host trust labels.
// Raw fields preserve integer timestamps and nested values.
func (fields agentFields) project(raw json.RawMessage) (json.RawMessage, error) {
	if len(fields) == 0 {
		return raw, nil
	}
	type object = map[string]json.RawMessage
	var result object
	if err := jsonx.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	filter := func(group object) error {
		if group["agents"] == nil {
			return nil
		}
		var agents []object
		if err := jsonx.Unmarshal(group["agents"], &agents); err != nil {
			return err
		}
		for _, row := range agents {
			maps.DeleteFunc(row, func(key string, _ json.RawMessage) bool { return !fields[key] })
		}
		data, err := jsonx.Marshal(agents)
		group["agents"] = data
		return err
	}
	if err := filter(result); err != nil {
		return nil, err
	}
	if result["hosts"] != nil {
		var hosts []object
		if err := jsonx.Unmarshal(result["hosts"], &hosts); err != nil {
			return nil, err
		}
		for _, host := range hosts {
			if err := filter(host); err != nil {
				return nil, err
			}
		}
		data, err := jsonx.Marshal(hosts)
		if err != nil {
			return nil, err
		}
		result["hosts"] = data
	}
	return jsonx.Marshal(result)
}
