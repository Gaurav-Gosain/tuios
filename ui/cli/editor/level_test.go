package editor

import (
	"strings"
	"testing"
)

func TestLevelAcceptsItsPercentSign(t *testing.T) {
	for _, max := range []string{"100", "50"} {
		src := `<tml version="1"><col><card title="Effort"><gauge value="0" max="` + max + `"/></card></col></tml>`
		e, h := host(t, Options{Source: []byte(src)}, 80, 24)
		click(t, h, "Effort")
		h.Press("enter")
		h.Type("74%")
		h.Press("enter")
		if max == "50" {
			if e.typing == nil || e.typing.bad == "" {
				t.Fatal("a percentage became a count")
			}
			continue
		}
		h.Press("enter")
		if e.typing != nil || !strings.Contains(string(e.Source()), `value="74"`) {
			t.Fatal(h.Text())
		}
		h.Press("ctrl+z")
		if string(e.Source()) != src {
			t.Fatal("undo did not restore the level")
		}
	}
}
