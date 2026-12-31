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

//go:embed error_codes.bin.gz
var errorCodesBinGZ []byte

type verbSchemaSpec struct {
	params  string
	returns string
	stream  string
	render  string
}

type errorCodeEntry struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

var (
	verbSchemasOnce sync.Once
	verbSchemasMap  map[string]verbSchemaSpec

	errorCodesOnce sync.Once
	errorCodesList []errorCodeEntry
)

type gzBinReader struct {
	s string
	i int
}

func newGZBinReader(gzBytes []byte) gzBinReader {
	gz, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		panic(err)
	}
	raw, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil {
		panic(err)
	}
	return gzBinReader{s: string(raw)}
}

func (r *gzBinReader) uvarint() int {
	var v uint64
	var sh uint
	for {
		b := r.s[r.i]
		r.i++
		if b < 0x80 {
			return int(v | uint64(b)<<sh)
		}
		v |= uint64(b&0x7f) << sh
		sh += 7
	}
}

func (r *gzBinReader) str() string {
	n := r.uvarint()
	if n == 0 {
		return ""
	}
	v := r.s[r.i : r.i+n]
	r.i += n
	return v
}

func loadVerbSchemas() map[string]verbSchemaSpec {
	verbSchemasOnce.Do(func() {
		r := newGZBinReader(verbSchemasBinGZ)
		count := r.uvarint()
		out := make(map[string]verbSchemaSpec, count)
		for range count {
			name := r.str()
			out[name] = verbSchemaSpec{
				params:  r.str(),
				returns: r.str(),
				stream:  r.str(),
				render:  r.str(),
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

func errorCodeCatalog() []errorCodeEntry {
	errorCodesOnce.Do(func() {
		r := newGZBinReader(errorCodesBinGZ)
		count := r.uvarint()
		out := make([]errorCodeEntry, count)
		for i := range count {
			out[i] = errorCodeEntry{
				Code:        r.str(),
				Description: r.str(),
			}
		}
		errorCodesList = out
	})
	return errorCodesList
}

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

func verbSchema(name string) verbSchemaSpec {
	return loadVerbSchemas()[name]
}

func (e verbEntry) rawParams() string {
	if e.paramSpec != "" {
		return e.paramSpec
	}
	return verbSchema(e.name).params
}

func (e verbEntry) paramHas(name string) bool {
	return verbParamHasName(e.rawParams(), name)
}

func (e verbEntry) paramsList() []verbParam {
	return parseVerbParams(e.rawParams())
}

func (e verbEntry) returnsList() []verbParam {
	return parseVerbParams(verbSchema(e.name).returns)
}

func (e verbEntry) streamSpec() *verbStream {
	return parseVerbStream(verbSchema(e.name).stream)
}

func (e verbEntry) renderSpec() string {
	return verbSchema(e.name).render
}

func parseVerbStream(raw string) *verbStream {
	if raw == "" {
		return nil
	}
	if raw == "*" {
		return &verbStream{}
	}
	if p, vals, ok := strings.Cut(raw, "="); ok {
		return &verbStream{Param: p, Values: strings.Split(vals, "|")}
	}
	return nil
}

func verbParamName(item string) string {
	item = strings.TrimPrefix(strings.TrimPrefix(item, "*"), "?")
	if i := strings.IndexByte(item, '{'); i >= 0 && strings.HasSuffix(item, "}") {
		item = item[:i]
	} else if i := strings.IndexByte(item, '@'); i >= 0 {
		item = item[:i]
	}
	if i := strings.IndexByte(item, '='); i >= 0 {
		item = item[:i]
	}
	if i := strings.IndexByte(item, ':'); i >= 0 {
		item = item[:i]
	}
	return item
}

func verbParamHasName(spec, target string) bool {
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
		if verbParamName(item) == target {
			return true
		}
	}
	return false
}

func verbParamNames(spec string) []string {
	if spec == "" || spec == "-" {
		return nil
	}
	out := make([]string, 0, strings.Count(spec, ";")+1)
	for spec != "" {
		var item string
		if i := strings.IndexByte(spec, ';'); i >= 0 {
			item, spec = spec[:i], spec[i+1:]
		} else {
			item, spec = spec, ""
		}
		out = append(out, verbParamName(item))
	}
	return out
}

func buildVerbMap(defs []verbDef) map[string]verbEntry {
	out := make(map[string]verbEntry, len(defs))
	for _, d := range defs {
		out[d.name] = verbEntry{
			name:    d.name,
			handler: d.handler,
			scope:   d.scope,
			grant:   d.grant,
			link:    d.link,
			rules:   d.rules,
			hosted:  d.hosted,
			keeps:   d.keeps,
		}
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
