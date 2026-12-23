package session

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type verbDef struct {
	name    string
	scope   scopeKind
	link    linkNeed
	params  string
	returns string
	stream  string
	render  string
	handler verbHandler
}

func buildVerbMap(defs []verbDef) map[string]verbEntry {
	out := make(map[string]verbEntry, len(defs))
	for _, d := range defs {
		e := verbEntry{
			paramsSpec:  d.params,
			returnsSpec: d.returns,
			handler:     d.handler,
			scope:       d.scope,
			link:        d.link,
			render:      d.render,
		}
		if d.stream != "" {
			if d.stream == "*" {
				e.stream = &verbStream{}
			} else if p, vals, ok := strings.Cut(d.stream, "="); ok {
				e.stream = &verbStream{Param: p, Values: strings.Split(vals, "|")}
			}
		}
		out[d.name] = e
	}
	return out
}

func specHasParam(spec, name string) bool {
	if spec == "" || spec == "-" {
		return false
	}
	for spec != "" {
		var item string
		if i := strings.IndexByte(spec, ';'); i >= 0 {
			item, spec = spec[:i], spec[i+1:]
		} else {
			item, spec = spec, ""
		}
		if strings.HasPrefix(item, "*") || strings.HasPrefix(item, "?") {
			item = item[1:]
		}
		if i := strings.IndexAny(item, "{@=:"); i >= 0 {
			item = item[:i]
		}
		if item == name {
			return true
		}
	}
	return false
}

func parseVerbParams(spec string) []verbParam {
	if spec == "" {
		return nil
	}
	if spec == "-" {
		return []verbParam{}
	}
	n := strings.Count(spec, ";") + 1
	out := make([]verbParam, 0, n)
	for spec != "" {
		var item string
		if i := strings.IndexByte(spec, ';'); i >= 0 {
			item, spec = spec[:i], spec[i+1:]
		} else {
			item, spec = spec, ""
		}
		var p verbParam
		if strings.HasPrefix(item, "*") {
			p.Required = true
			item = item[1:]
		}
		if strings.HasPrefix(item, "?") {
			p.Nullable = true
			item = item[1:]
		}
		if i := strings.IndexByte(item, '{'); i >= 0 && strings.HasSuffix(item, "}") {
			p.Accepted = strings.Split(item[i+1:len(item)-1], "|")
			item = item[:i]
		} else if i := strings.IndexByte(item, '@'); i >= 0 {
			p.Accepted = verbAcceptedList(item[i+1:])
			item = item[:i]
		}
		if i := strings.IndexByte(item, '='); i >= 0 {
			p.Default = item[i+1:]
			item = item[:i]
		}
		if i := strings.IndexByte(item, ':'); i >= 0 {
			p.Name = item[:i]
			p.Type = item[i+1:]
		} else {
			p.Name = item
			p.Type = "string"
		}
		out = append(out, p)
	}
	return out
}

func verbAcceptedList(key string) []string {
	switch key {
	case "events":
		return knownEventTypes
	case "attention_kinds":
		return AttentionKindNames
	case "agent_states":
		return AgentStateNames
	case "report_activity":
		return reportActivityEvents
	case "pane_grants":
		return config.PaneGrantNames
	case "pane_modes":
		return config.PaneModes
	case "lead_answers":
		return LeadAnswerNames
	case "grant_accepted":
		return grantAccepted
	case "lead_answer_accepted":
		return leadAnswerAccepted
	case "request_access":
		return requestAccessAccepted
	case "wait_conditions":
		return waitConditions
	case "scope_names":
		return scopeNames
	case "task_stages":
		return TaskStages
	default:
		panic("session: unknown verb accepted list " + key)
	}
}
