package loom

import (
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestTableFilterExpressions(t *testing.T) {
	const src = `<tml version="1"><state>{"a":"Ada","b":"Bo","rows":[{"name":"Ada"},{"name":"Bo"}]}</state><table rows="state.rows" filter="state.a"><column field="name"/></table></tml>`
	for _, expr := range []string{"state.a", "{state.a}"} {
		s := mustSurface(t, strings.Replace(src, "state.a", expr, 1))
		if got := s.Render(60, 10).String(); !strings.Contains(got, "Ada") || strings.Contains(got, "Bo") {
			t.Errorf("filter %q gave %q", expr, got)
		}
		next := mustSurface(t, strings.Replace(src, "state.a", "state.b", 1))
		if err := s.Replace(next.doc, true); err != nil {
			t.Fatal(err)
		}
		if got := s.Render(60, 10).String(); !strings.Contains(got, "Bo") || strings.Contains(got, "Ada") {
			t.Errorf("replacement gave %q", got)
		}
		if err := s.Patch([]tml.Op{{Op: "replace", Path: "/b", Value: []byte(`"Ada"`)}}); err != nil {
			t.Fatal(err)
		}
		if got := s.Render(60, 10).String(); !strings.Contains(got, "Ada") || strings.Contains(got, "Bo") {
			t.Errorf("patch gave %q", got)
		}
	}
}
