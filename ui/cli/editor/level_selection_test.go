package editor

import (
	"strings"
	"testing"
)

func TestLevelWithRoundedLabelEditsTheValue(t *testing.T) {
	for _, value := range []string{"30", "1.25"} {
		src := `<tml version="1"><col><card title="Effort"><gauge value="` + value + `" max="50"/></card></col></tml>`
		e, h := host(t, Options{Source: []byte(src)}, 80, 24)
		click(t, h, "Effort")
		h.Press("enter")
		if e.typing == nil || e.typing.was != value {
			t.Fatal(h.Text())
		}
		h.Type("21")
		h.Press("enter", "enter")
		if !strings.Contains(string(e.Source()), `value="21"`) || !strings.Contains(string(e.Source()), `title="Effort"`) {
			t.Fatal(string(e.Source()))
		}
	}
}
