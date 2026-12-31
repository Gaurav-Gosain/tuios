package app

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	navDeepMinQuery = 3
	navDeepDelay    = 250 * time.Millisecond
	navDeepBudget   = 3 * time.Second
	navDeepMax      = 200
)

type navDeepTickMsg struct{ gen uint64 }

// NavigatorDeepMsg is the answer of a deep search: the newest matching line
// of each pane found, by navDeepKey.
type NavigatorDeepMsg struct {
	Gen   uint64
	Query string
	Hits  map[string]string
}

func navDeepKey(machine, sessionName, window string) string {
	return machine + "\x00" + sessionName + "\x00" + window
}

func (m *OS) navMachine(s *navSession) string {
	if s.Host == "" {
		return m.attachedMachine()
	}
	return s.Host
}

func (m *OS) navigatorDeepSchedule() {
	nav := &m.navigator
	nav.deepGen++
	if nav.deepCancel != nil {
		nav.deepCancel()
		nav.deepCancel = nil
	}
	q := strings.TrimSpace(nav.list.Query.String())
	if m.privacy.on || len([]rune(q)) < navDeepMinQuery || m.DaemonClient == nil {
		nav.deep, nav.deepQuery = nil, ""
		return
	}
	gen := nav.deepGen
	nav.pendingCmd = tea.Tick(navDeepDelay, func(time.Time) tea.Msg { return navDeepTickMsg{gen: gen} })
}

// TakeNavigatorCmd returns and clears what the last navigator key started.
func (m *OS) TakeNavigatorCmd() tea.Cmd {
	cmd := m.navigator.pendingCmd
	m.navigator.pendingCmd = nil
	return cmd
}

func (m *OS) navigatorDeepSearch(msg navDeepTickMsg) tea.Cmd {
	nav := &m.navigator
	if !nav.open || msg.gen != nav.deepGen || m.DaemonClient == nil {
		return nil
	}
	q := strings.TrimSpace(nav.list.Query.String())
	var machines []string
	for i := range nav.sessions {
		s := &nav.sessions[i]
		if s.Note != "" {
			continue
		}
		if mc := m.navMachine(s); !slices.Contains(machines, mc) {
			machines = append(machines, mc)
		}
	}
	build := m.DaemonClient.ClientVersion()
	ctx, cancel := context.WithTimeout(context.Background(), navDeepBudget)
	nav.deepCancel = cancel
	gen := msg.gen
	return func() tea.Msg {
		defer cancel()
		found := make([]map[string]string, len(machines))
		var wg sync.WaitGroup
		for i, machine := range machines {
			wg.Go(func() { found[i] = navDeepOn(ctx, machine, build, q) })
		}
		wg.Wait()
		hits := map[string]string{}
		for _, f := range found {
			maps.Copy(hits, f)
		}
		return NavigatorDeepMsg{Gen: gen, Query: q, Hits: hits}
	}
}

func navDeepOn(ctx context.Context, machine, build, q string) map[string]string {
	var c *session.VerbClient
	var err error
	if machine == federation.LocalHostName {
		c, err = session.DialVerbClientAs(build)
	} else {
		c, _, err = session.DialVerbClientThroughHost(machine, build)
	}
	if err != nil {
		return nil
	}
	raw, err := c.CallWithTimeout("search-panes", map[string]any{
		"query": q, "per_pane": 1, "max": navDeepMax,
	}, navCallTimeoutFor(ctx))
	_ = c.Close()
	if err != nil {
		return nil
	}
	var res struct {
		Matches []struct {
			Session string `json:"session"`
			Window  string `json:"window"`
			Text    string `json:"text"`
		} `json:"matches"`
	}
	if jsonx.Unmarshal(raw, &res) != nil {
		return nil
	}
	hits := map[string]string{}
	for _, mt := range res.Matches {
		k := navDeepKey(machine, mt.Session, mt.Window)
		if _, ok := hits[k]; !ok {
			hits[k] = strings.TrimSpace(mt.Text)
		}
	}
	return hits
}

// ApplyNavigatorDeep keeps the answer of the newest deep search.
func (m *OS) ApplyNavigatorDeep(msg NavigatorDeepMsg) {
	nav := &m.navigator
	if !nav.open || msg.Gen != nav.deepGen {
		return
	}
	before, had := m.navigatorSelectedKey()
	nav.deep, nav.deepQuery = msg.Hits, msg.Query
	nav.deepCancel = nil
	m.navigatorRestore(before, had && nav.list.Cursor > 0)
	m.MarkAllDirty()
}

func (m *OS) navDeepSnippet(q string, s *navSession, p *navPane) (string, bool) {
	nav := &m.navigator
	if m.privacy.on || nav.deepQuery != q || len(nav.deep) == 0 {
		return "", false
	}
	snip, ok := nav.deep[navDeepKey(m.navMachine(s), s.Name, p.ID)]
	return snip, ok
}
