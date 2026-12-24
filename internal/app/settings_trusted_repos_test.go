package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestTheSettingsPageRemovesATrustedRepository: the page lists what the
// daemon holds, one enter asks, esc keeps it, and the second enter removes it.
func TestTheSettingsPageRemovesATrustedRepository(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	repos := []session.TrustedRepo{{Path: "/src/api", AddedAt: time.Now().UnixNano()}, {Path: "/src/web", AddedAt: time.Now().UnixNano()}}
	var removed []string
	m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "trusted-repos" || p["human_nonce"] != "nonce" {
			t.Errorf("the page sent %s %v", verb, p)
		}
		if p["action"] == session.TrustedReposRemove {
			removed = append(removed, p["repo"].(string))
			repos = repos[1:]
		}
		return json.Marshal(map[string]any{"repos": repos})
	}, func() string { return "nonce" })
	press := func(i int) {
		t.Helper()
		if cmd := m.trustedRepoRows()[i].activate(m); cmd != nil {
			m.applyTrustedRepos(cmd().(TrustedReposMsg))
		}
	}
	m.applyTrustedRepos(m.trustedReposItem().activate(m)().(TrustedReposMsg))
	if rows := m.trustedRepoRows(); len(rows) != 2 || rows[0].Label != "api" || !strings.Contains(rows[0].Desc, "/src/api") {
		t.Fatalf("the page shows %d rows, first %q", len(rows), rows[0].Label)
	}
	press(0)
	if len(removed) != 0 || m.trustedRepoRows()[0].Label != "Remove api?" {
		t.Fatalf("one enter removed %v and shows %q", removed, m.trustedRepoRows()[0].Label)
	}
	if !m.SettingsBack() || m.trustedRepoRows()[0].Label != "api" {
		t.Fatal("esc did not keep the repository")
	}
	press(0)
	press(0)
	if len(removed) != 1 || removed[0] != "/src/api" || len(m.trustedRepoRows()) != 1 {
		t.Errorf("two enters removed %v and left %d rows", removed, len(m.trustedRepoRows()))
	}
}
