package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/quota"
)

type quotaMsg struct{ rows []quota.Reading }

func (m *OS) fetchQuota() tea.Cmd {
	if m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	for _, e := range m.inboxAgentsList() {
		if e.Host != "" || !quota.Supported(e.Harness) {
			continue
		}
		call := m.inboxActCaller()
		return func() tea.Msg {
			raw, err := call("pane-usage", map[string]any{"quota": true}, 25*time.Second)
			var res struct {
				Quota []quota.Reading `json:"quota"`
			}
			if err != nil || jsonx.Unmarshal(raw, &res) != nil {
				return nil
			}
			return quotaMsg{res.Quota}
		}
	}
	m.Inbox.agents.quota.rows = nil
	return nil
}

func (m *OS) drawQuota(c *ckCanvas, l ckLook, y int, now time.Time) int {
	if c.h < 16 || c.w < 50 {
		return 0
	}
	n := 0
	for _, r := range m.Inbox.agents.quota.rows {
		if r.At.IsZero() || n >= c.h/4 {
			continue
		}
		for _, e := range m.inboxAgentsList() {
			if e.Host != "" || e.Harness != r.Harness {
				continue
			}
			line := r.Text(now)
			if ckWidth(ckSeg{t: line}) > c.w-4 {
				line = strings.ReplaceAll(line, " resets ", " @ ")
			}
			name, details, _ := strings.Cut(line, "  ")
			name = ckTrunc(name, max(8, c.w-6-ckWidth(ckSeg{t: details})))
			c.text(2, y+n, c.w-2, ckSeg{t: name, fg: l.pal.Fg, attrs: ckBold}, ckSeg{t: "  " + details, fg: l.pal.FgDim})
			n++
			break
		}
	}
	return n
}
