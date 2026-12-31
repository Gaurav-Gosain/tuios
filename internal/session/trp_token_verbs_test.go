package session

import (
	"regexp"
	"testing"
)

var targetShaped = regexp.MustCompile(`session|window|pane|path|host|pid|dir|cwd|file|attach|select|repo|^to$|^from$|^under$|^holder$|^name$`)

// TestTokenVerbParamsCoverTheRegistry holds the verbs an agent token may call
// to the verb registry. tokenVerbParams is every verb an agent token without
// the admin grant may call, with the role of each parameter; any other verb or
// parameter is refused. A session or session id role must name the session of
// the token, a pane role a pane in it, and a refused role must be absent or
// empty: it names a local path, a process, another machine, or more than one
// session. A parameter a verb gains must get a role before a token
// may give it, and a parameter shaped like a target must not be inert.
//
// Negative control: give stream-pane's session_id the inert role, and the
// target check fails.
func TestTokenVerbParamsCoverTheRegistry(t *testing.T) {
	reg := verbRegistry()
	for verb, roles := range tokenVerbParams() {
		e, ok := reg[verb]
		if !ok {
			t.Errorf("%s is in tokenVerbParams and not in the registry", verb)
			continue
		}
		switch grantKind(verb) {
		case scopeDeny, scopeGlobal, scopeSelf:
			t.Errorf("%s needs admin or writes a pane's own record, so it cannot be in tokenVerbParams", verb)
		}
		declared := map[string]bool{}
		for _, p := range e.paramsList() {
			declared[p.Name] = true
			if roles[p.Name] == 0 {
				t.Errorf("%s takes %s, and tokenVerbParams gives it no role. Give it one", verb, p.Name)
			}
		}
		for name, role := range roles {
			if !declared[name] {
				t.Errorf("tokenVerbParams gives %s a parameter %s that the registry does not declare", verb, name)
			}
			if role == tokInert && targetShaped.MatchString(name) && !inertTargetShaped[verb+"."+name] {
				t.Errorf("%s.%s looks like a target and is inert: give it the session, session id, pane or refused role", verb, name)
			}
		}
	}
}

var inertTargetShaped = map[string]bool{
	"hello.term":         true,
	"list-windows.rail":  true,
	"stream-pane.viewer": true,
}
