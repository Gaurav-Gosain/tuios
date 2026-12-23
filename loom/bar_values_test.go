package loom

import (
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestAppColumnValues(t *testing.T) {
	for _, app := range []bool{true, false} {
		doc, err := tml.ParseXML([]byte(`<tml version="1"><bar h="8" x="time" y="cups" data='[{"time":"10 am","cups":31,"role":"info"},{"time":"3 pm","cups":"closed"}]'/></tml>`), nil)
		if err != nil {
			t.Fatal(err)
		}
		if app {
			doc.SetAttr("id", tml.StringValue(AppID))
		}
		s, err := New(doc, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := s.Render(48, 12).String()
		if strings.Contains(got, "?") != app || app && !strings.Contains(got, "31") {
			t.Fatal(got)
		}
	}
}
