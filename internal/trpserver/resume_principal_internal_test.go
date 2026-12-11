package trpserver

import (
	"testing"

	"tuios.dev/trp/session"
)

func TestResumeNeedsTheSamePrincipal(t *testing.T) {
	plain := session.Principal{Fingerprint: "SHA256:k"}
	id := session.NewSessionID()
	s := &Server{sessions: map[session.SessionID]*clientSession{id: {principal: plain}}}
	if !s.holds(id, plain) {
		t.Fatal("the same key does not resume its own session")
	}
	for name, p := range map[string]session.Principal{
		"a link-only line": {Fingerprint: "SHA256:k", Command: "tuios stdio-proxy --as laptop"},
		"another key":      {Fingerprint: "SHA256:other"},
		"an agent token":   {Fingerprint: "SHA256:k", Token: "t1", Scopes: []string{"read"}},
	} {
		if s.holds(id, p) {
			t.Errorf("%s resumes the session of a plain key", name)
		}
	}

	tok := session.Principal{Fingerprint: "token:t1", Token: "t1", Scopes: []string{"admin"}}
	s.sessions[id] = &clientSession{principal: tok}
	if s.holds(id, session.Principal{Fingerprint: "token:t1", Token: "t1", Scopes: []string{"read"}}) {
		t.Error("a token with fewer scopes resumes the session of its wider scopes")
	}
}
