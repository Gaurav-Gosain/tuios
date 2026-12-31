package app

import "testing"

func TestNavigatorRejectsDeepReplyFromPreviousOpen(t *testing.T) {
	for _, query := range []string{"amber", "violet"} {
		t.Run(query, func(t *testing.T) {
			m := openNavOS(t)
			m.NavigatorPaste("amber")
			old := NavigatorDeepMsg{Gen: m.navigator.deepGen, Query: "amber", Hits: map[string]string{"pane": "old amber"}}
			m.CloseNavigator()
			m.OpenNavigator()
			m.NavigatorPaste(query)
			m.ApplyNavigatorDeep(NavigatorDeepMsg{Gen: m.navigator.deepGen, Query: query, Hits: map[string]string{"pane": "new " + query}})
			m.ApplyNavigatorDeep(old)
			if m.navigator.deepQuery != query || m.navigator.deep["pane"] != "new "+query {
				t.Fatalf("got %q for %q after the old reply", m.navigator.deep["pane"], m.navigator.deepQuery)
			}
		})
	}
}
