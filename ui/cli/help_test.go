package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpForHelp(t *testing.T) {
	for _, topic := range []string{"help", "--help", "-h", "chart"} {
		var out bytes.Buffer
		code := Main("kit", []string{"help", topic}, IO{Out: &out, Err: &out})
		want := "kit COMMAND"
		if topic == "chart" {
			want = "kit chart"
		}
		if code != OK || !strings.Contains(out.String(), want) {
			t.Errorf("%s: %d %s", topic, code, out.String())
		}
	}
}
