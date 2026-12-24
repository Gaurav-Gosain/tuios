package session

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

var waitVerbs = map[string]bool{
	"read-agent": true,
	"ask-agent":  true,
	"run":        true,
	"wait-for":   true,
	"wait-dir":   true,
	"popup":      true,
	"delegate":   true,
}

func (d *Daemon) answerVerb(cs *connState, verb string, entry verbEntry, params json.RawMessage) (any, *verbError) {
	result, verr := entry.handler(d, cs, params)
	if waitVerbs[verb] {
		if taken := d.accessTaken(cs, verb, params); taken != nil {
			return nil, taken
		}
	}
	return result, verr
}

func (d *Daemon) accessTaken(cs *connState, verb string, params json.RawMessage) *verbError {
	verr := d.waitRefusal(cs, verb, params)
	if verr == nil {
		return nil
	}
	hint := &VerbHint{Detail: "What " + verb + " typed or started before that stays. Its result is not shown."}
	if verr.Hint != nil {
		hint.Verb, hint.Command, hint.Missing, hint.Table = verr.Hint.Verb, verr.Hint.Command, verr.Hint.Missing, verr.Hint.Table
	}
	return hintedVerbError(verr.Code, "the access changed while "+verb+" waited. "+verr.Message, hint)
}

func (d *Daemon) waitRefusal(cs *connState, verb string, params json.RawMessage) *verbError {
	if cs == nil {
		return nil
	}
	if verr := d.checkLinkVerb(cs, verb); verr != nil {
		return verr
	}
	params = d.followMovedWindow(d.followRenamedSession(verb, params))
	m := map[string]json.RawMessage{}
	_ = jsonx.Unmarshal(params, &m)
	str := func(name string) string {
		var s string
		if raw, ok := m[name]; ok {
			_ = jsonx.Unmarshal(raw, &s)
		}
		return s
	}
	switch {
	case verb == "wait-for" && str("condition") == waitFile && str("path") != "":
		if verr := d.fileWaitRefusal(cs, filepath.Clean(str("path"))); verr != nil {
			return verr
		}
	case verb == "wait-dir" && str("dir") != "":
		if verr := d.checkLinkRead(cs, filepath.Clean(str("dir"))); verr != nil {
			return verr
		}
	}
	if cs.viaLink {
		return nil
	}
	delete(m, "window")
	if name := strings.TrimSpace(str("session")); name != "" {
		if sess, _ := d.manager.ResolveSession(name); sess == nil {
			delete(m, "session")
		}
	}
	raw, err := jsonx.Marshal(m)
	if err != nil {
		return newVerbError(ErrVerbInternal, "could not encode params")
	}
	_, verr := d.checkGrantsAt(cs, verb, raw, true)
	return verr
}
