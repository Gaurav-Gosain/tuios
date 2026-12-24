package phone

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestLiveCardWords: one agent has its step and a timer. Several agents have
// one line each, the one that needs the person first, with fixed times.
func TestLiveCardWords(t *testing.T) {
	at := func(h, m int) int64 { return time.Date(2026, 1, 2, h, m, 0, 0, time.UTC).UnixNano() }
	agent := func(name, state, step string, since int64) dc.Agent {
		return dc.Agent{Session: "web", Window: name, Name: name, State: state, Message: step, StateAt: since}
	}
	keys := []AgentKey{}
	for _, w := range []string{"api", "docs", "ui", "db", "e1", "e2"} {
		keys = append(keys, AgentKey{"studio", "web", w})
	}
	card := func(up bool, agents ...dc.Agent) LiveCard {
		return LiveCardOf([]Machine{{Name: "studio", State: appui.State{Up: up, Agents: agents}}}, keys, 5, time.UTC)
	}
	api, docs := agent("api", dc.AgentWorking, "Runs go test.\nsecond line", at(10, 42)), agent("docs", dc.AgentNeedsInput, "Which port?", at(10, 50))
	ui, db := agent("ui", dc.AgentIdle, "", at(11, 1)), agent("db", dc.AgentErrored, "", at(11, 2))
	quiet := api
	quiet.QuietSince = at(10, 44)
	gone := quiet
	gone.State = dc.AgentUnknown
	remote := agent("docs", dc.AgentWorking, "", at(9, 0))
	remote.Host = "elsewhere"
	for name, tc := range map[string]struct {
		got                      LiveCard
		title, body, short, chip string
		open                     string
	}{
		"one at work":         {card(true, api), "api is at work", "Runs go test\nweb on studio", "web on studio", "At work", "api"},
		"one of another host": {card(true, api, remote), "api is at work", "Runs go test\nweb on studio", "web on studio", "At work", "api"},
		"one that asks":       {card(true, docs), "docs needs you", "web on studio", "web on studio", "Asks", "docs"},
		"one that ended":      {card(true, ui), "ui finished", "web on studio", "web on studio", "Done", "ui"},
		"one that is quiet":   {card(true, quiet), "api is at work", "Runs go test\nweb on studio\nQuiet since 10:44", "web on studio\nQuiet since 10:44", "Quiet", "api"},
		"one without news":    {card(true, gone), "No news from api", "web on studio\nQuiet since 10:44", "web on studio\nQuiet since 10:44", "Quiet", "api"},
		"one quiet, one at work": {card(true, quiet, agent("e1", dc.AgentWorking, "", at(9, 0))), "2 agents are at work",
			"e1: At work since 09:00\napi: Runs go test, quiet since 10:44", "e1: At work since 09:00\napi: Quiet since 10:44", "2 work", ""},
		"four": {card(true, api, ui, db, docs), "1 agent needs you, 1 is at work",
			"docs: Needs you\napi: Runs go test, at work since 10:42\ndb: Stopped with an error at 11:02\nui: Finished at 11:01",
			"docs: Needs you\napi: At work since 10:42\ndb: Stopped with an error at 11:02\nui: Finished at 11:01", "Asks", "docs"},
		"one at work, lost": {card(false, api), "api was at work", "Runs go test\nweb on studio\nstudio is not connected. This is what it said last.",
			"web on studio\nstudio is not connected. This is what it said last.", "Offline", "api"},
		"two at work": {card(true, api, agent("e1", dc.AgentWorking, "", at(9, 0))), "2 agents are at work",
			"e1: At work since 09:00\napi: Runs go test, at work since 10:42", "e1: At work since 09:00\napi: At work since 10:42", "2 work", ""},
		"two at work, lost": {card(false, api, agent("e1", dc.AgentWorking, "", at(9, 0))), "2 agents were at work",
			"e1: Not connected\napi: Runs go test, not connected", "e1: Not connected\napi: Not connected", "Offline", ""},
		"an agent that nobody follows": {card(true, agent("other", dc.AgentWorking, "", 0)), "", "", "", "Done", ""},
	} {
		if tc.got.Title != tc.title || tc.got.Body != tc.body || tc.got.Short != tc.short || tc.got.Chip != tc.chip || tc.got.Open.Window != tc.open {
			t.Errorf("%s: got %+v", name, tc.got)
		}
	}
	for want, c := range map[string]LiveCard{"works": card(true, quiet, ui, db), "needs": card(false, api, docs), "lost": card(false, api), "stopped": card(true, ui, db), "ended": card(true, ui)} {
		if c.Mood != want {
			t.Errorf("the mood is %q, want %q", c.Mood, want)
		}
	}
	few := LiveCardOf([]Machine{{Name: "studio", State: appui.State{Up: true, Agents: []dc.Agent{api, ui, db, docs}}}}, keys, 3, time.UTC)
	if !strings.HasSuffix(few.Body, "\ndb: Stopped with an error at 11:02\nAnd 1 more.") {
		t.Errorf("a card with room for 3 agents says %q", few.Body)
	}
	api.Meta = map[string]any{appui.MetaNow: "Bash: go test ./..."}
	if c := card(true, api); c.Body != "Running go test ./...\nweb on studio" {
		t.Errorf("the tool that runs now does not show: %+v", c)
	}
	if c := card(true, api); c.Since != at(10, 42) {
		t.Errorf("one agent has no timer: %+v", c)
	}
	if c := card(true, api, docs, ui, db, agent("e1", dc.AgentWorking, "", 0), agent("e2", dc.AgentWorking, "", 0)); c.Working != 3 || c.Since != 0 || c.Body[len(c.Body)-11:] != "And 1 more." {
		t.Errorf("six agents: %+v", c)
	}
}
