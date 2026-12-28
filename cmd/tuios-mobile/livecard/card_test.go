package livecard

import (
	"slices"
	"strings"
	"testing"
)

func agent(s State) Agent { return Agent{Name: "billing-split", Where: "web on devbox", State: s} }

func planned(a Agent) Agent { a.Plan = &Plan{Done: 4, At: 5, Total: 7}; return a }

func said(a Agent) Agent { a.Say = "Rounding happens twice."; return a }

// TestTheLookFollowsTheWork: Automatic picks by the number of agents and what
// they need. A choice of the person stays.
func TestTheLookFollowsTheWork(t *testing.T) {
	w, n, e := agent(Works), agent(Needs), agent(Ended)
	for name, tc := range map[string]struct {
		c    Card
		want Look
	}{
		"one asks":                {Card{Agents: []Agent{said(n)}}, Task},
		"one asks, two work":      {Card{Agents: []Agent{n, w, w}}, Task},
		"two ask":                 {Card{Agents: []Agent{n, n}}, List},
		"three work":              {Card{Agents: []Agent{planned(w), w, w}}, List},
		"seven work":              {Card{Agents: []Agent{w, w, w}, More: 4}, List},
		"one with a plan":         {Card{Agents: []Agent{planned(said(w))}}, Task},
		"one that said something": {Card{Agents: []Agent{said(w)}}, Tilly},
		"one that is silent":      {Card{Agents: []Agent{w}}, Task},
		"one ended, first card":   {Card{Agents: []Agent{said(e)}}, Tilly},
		"three ended, first card": {Card{Agents: []Agent{e, e, e}}, List},
		"one that lost its link":  {Card{Agents: []Agent{agent(Lost)}}, Task},
		"nobody":                  {Card{}, Task},
	} {
		var h Chooser
		if got := h.Choose(Automatic, tc.c, true); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		for _, wish := range []Look{Task, List, Tilly} {
			if got := h.Choose(wish, tc.c, true); got != wish {
				t.Errorf("%s: the person chose %q and gets %q", name, wish, got)
			}
		}
	}
}

// TestTheLookDoesNotFlip: a new step, a plan or new words leave the look as it
// is. A question changes it, and the end does not.
func TestTheLookDoesNotFlip(t *testing.T) {
	var h Chooser
	w := agent(Works)
	for i, step := range []struct {
		agents []Agent
		known  bool
		want   Look
	}{
		{[]Agent{w}, false, Task},
		{[]Agent{said(w)}, true, Tilly},
		{[]Agent{planned(said(w))}, true, Tilly},
		{[]Agent{w}, true, Tilly},
		{[]Agent{agent(Lost)}, true, Tilly},
		{[]Agent{agent(Needs)}, true, Task},
		{[]Agent{said(w)}, true, Tilly},
		{[]Agent{w, w}, true, List},
		{[]Agent{w, agent(Ended)}, true, List},
		{[]Agent{agent(Ended), agent(Ended)}, true, List},
		{[]Agent{agent(Ended)}, true, List},
	} {
		if got := h.Choose(Automatic, Card{Agents: step.agents}, step.known); got != step.want {
			t.Fatalf("step %d: %q, want %q", i, got, step.want)
		}
	}
}

// TestTheTextOfAnAgentIsForeign: no character turns, hides or breaks the text,
// and a cut never splits one.
func TestTheTextOfAnAgentIsForeign(t *testing.T) {
	if got := Clean("a\U0000202eb\x1b[31m\n\tc\U0000200b\U00002066 d\x00\xff"); got != "ab[31m c d" {
		t.Errorf("clean: %q", got)
	}
	family := "\U0001f468\U0000200d\U0001f469\U0000200d\U0001f467"
	accent := "\U00000301"
	for in, want := range map[string]string{
		"abc":                             "abc",
		"abcd":                            "ab…",
		family + family + family:          family + family + family,
		family + "e" + accent + "xyz":     family + "e" + accent + "…",
		"a" + strings.Repeat(accent, 500): "…",
	} {
		if got := Cut(in, 3); got != want {
			t.Errorf("cut %q: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"Fixed v1.2 in split.go. All pass.": "Fixed v1.2 in split.go.",
		"Use one, e.g. the first. Then go.": "Use one, e.g. the first.",
		"No end":                            "No end",
		"Done!\nMore":                       "Done!",
	} {
		if got := FirstSentence(in); got != want {
			t.Errorf("first sentence of %q: %q", in, got)
		}
	}
}

// TestACommandIsWholeOrHasNoAllow: the card never offers to allow what it does
// not show as it is.
func TestACommandIsWholeOrHasNoAllow(t *testing.T) {
	for cmd, whole := range map[string]bool{
		"git push origin billing-split":   true,
		"echo a\nrm -rf b":                false,
		"echo a\tb":                       false,
		"echo \U0000202eab":               false,
		"echo a\U0000200db":               false,
		"echo \xff":                       false,
		"echo " + strings.Repeat("a", 90): false,
	} {
		a := agent(Needs)
		a.Ask = &Ask{ID: "x", Command: cmd, May: []string{Deny, Allow}}
		got := Card{Agents: []Agent{a}}.Fit().Agents[0].Ask
		want := []string{Deny}
		if whole {
			want = append(want, Allow)
		}
		if !slices.Equal(got.May, want) || whole != (got.Command == cmd) || got.Long == whole {
			t.Errorf("%q: %+v", cmd, got)
		}
	}
	a := agent(Needs)
	a.Ask = &Ask{Command: "ls", Risky: true, May: []string{Deny, Allow}}
	if got := (Card{Agents: []Agent{a}}).Fit().Agents[0].Ask.May; !slices.Equal(got, []string{Deny}) {
		t.Errorf("a risky request: %v", got)
	}
}

// TestTheCardFitsTheRoomOfiOS: seven agents with the longest texts fit, the
// first keeps its question, and the card that came in stays as it is.
func TestTheCardFitsTheRoomOfiOS(t *testing.T) {
	for _, char := range []string{"a", "/", "\"", "\U0001f916", "界", "\U0001f468\U0000200d\U0001f469\U0000200d\U0001f467\U0000200d\U0001f466"} {
		long := strings.Repeat(char, 2000)
		c := Card{Look: List, Title: long, Side: long, Body: long + "\n" + long, Short: long, Chip: long}
		for range 7 {
			c.Agents = append(c.Agents, Agent{Name: long, Where: long, State: Needs, Since: 1766645000000, Took: 1766645000000,
				Step: &Step{Kind: Edit, Word: "Edit", Text: long}, Plan: &Plan{Done: 4, At: 5, Total: 7, Now: long}, Changes: &Changes{6, 164, 51}, Say: long,
				Ask: &Ask{ID: strings.Repeat("x", 80), Kind: "approval", Words: long, Note: long, Command: "git push", May: []string{Deny, Allow}}})
		}
		got := c.Fit()
		if got.size() > stateMost {
			t.Errorf("%q: %d bytes", char, got.size())
		}
		if first := got.Agents[0].Ask; first.Command != "git push" || len(first.May) != 2 || len(got.Agents)+got.More != 7 {
			t.Errorf("%q: %+v and %d more", char, first, got.More)
		}
		if c.Agents[0].Step.Text != long || len(c.Agents) != 7 {
			t.Error("Fit changed the card that came in")
		}
	}
}
