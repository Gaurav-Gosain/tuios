package session

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestSubscribeHelpMatchesEventHub(t *testing.T) {
	data, err := os.ReadFile("../../cmd/tuios/cmd_docs.json")
	if err != nil {
		t.Fatal(err)
	}
	var docs map[string]struct{ Long string }
	if err := json.Unmarshal(data, &docs); err != nil {
		t.Fatal(err)
	}
	help := docs["tuios subscribe"].Long
	var optIn, unretained []string
	for _, name := range EventTypeNames {
		ev := &streamEvent{Type: name, Seq: 1}
		if !(eventFilter{}).match(ev) {
			optIn = append(optIn, name)
		}
		h := newEventHub()
		h.retain(ev)
		if len(h.ring) == 0 {
			unretained = append(unretained, name)
		}
	}
	for heading, want := range map[string][]string{
		"These event types require an explicit request.": optIn,
		"The daemon cannot replay these event types.":    unretained,
	} {
		_, rest, ok := strings.Cut(help, heading+"\n\n")
		if !ok {
			t.Errorf("subscribe help has no list after %q", heading)
			continue
		}
		list, _, _ := strings.Cut(rest, "\n\n")
		got := strings.Fields(strings.ReplaceAll(list, ",", " "))
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s Help lists %v, want %v", heading, got, want)
		}
	}
}
