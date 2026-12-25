package session

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

//go:generate go run gen_verb_schemas.go

//go:embed verb_schemas.bin.gz
var verbSchemasBinGZ []byte

type verbSchemaSpec struct {
	params  string
	returns string
	stream  string
	render  string
}

var (
	verbSchemasOnce sync.Once
	verbSchemasMap  map[string]verbSchemaSpec
)

func loadVerbSchemas() map[string]verbSchemaSpec {
	verbSchemasOnce.Do(func() {
		gz, err := gzip.NewReader(bytes.NewReader(verbSchemasBinGZ))
		if err != nil {
			panic(err)
		}
		raw, err := io.ReadAll(gz)
		_ = gz.Close()
		if err != nil {
			panic(err)
		}
		s := string(raw)
		i := 0
		uvarint := func() int {
			var v uint64
			var sh uint
			for {
				b := s[i]
				i++
				if b < 0x80 {
					return int(v | uint64(b)<<sh)
				}
				v |= uint64(b&0x7f) << sh
				sh += 7
			}
		}
		str := func() string {
			n := uvarint()
			if n == 0 {
				return ""
			}
			v := s[i : i+n]
			i += n
			return v
		}
		count := uvarint()
		out := make(map[string]verbSchemaSpec, count)
		for range count {
			name := str()
			out[name] = verbSchemaSpec{
				params:  str(),
				returns: str(),
				stream:  str(),
				render:  str(),
			}
		}
		verbSchemasMap = out
	})
	return verbSchemasMap
}

type verbRule uint8

const (
	ruleAgent verbRule = 1 << iota
	ruleTypes
	ruleTypesNow
	ruleSaves
	ruleJudgeReads
	ruleTransfer
	rulePluginUI
)

type verbDef struct {
	name    string
	scope   scopeKind
	grant   scopeKind
	link    linkNeed
	rules   verbRule
	hosted  string
	keeps   string
	handler verbHandler
}

func verbHas(verb string, r verbRule) bool { return verbRegistry()[verb].rules&r != 0 }

func buildVerbMap(defs []verbDef) map[string]verbEntry {
	schemas := loadVerbSchemas()
	out := make(map[string]verbEntry, len(defs))
	for _, d := range defs {
		sc := schemas[d.name]
		e := verbEntry{
			params:  parseVerbParams(sc.params),
			returns: parseVerbParams(sc.returns),
			handler: d.handler,
			scope:   d.scope,
			grant:   d.grant,
			link:    d.link,
			rules:   d.rules,
			hosted:  d.hosted,
			keeps:   d.keeps,
			render:  sc.render,
		}
		if sc.stream != "" {
			if sc.stream == "*" {
				e.stream = &verbStream{}
			} else if p, vals, ok := strings.Cut(sc.stream, "="); ok {
				e.stream = &verbStream{Param: p, Values: strings.Split(vals, "|")}
			}
		}
		out[d.name] = e
	}
	return out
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
