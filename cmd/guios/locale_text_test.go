package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

var danglingPossessive = regexp.MustCompile(`([\pL}]+)['’]s([,.;:)]|$| (?:the|come|comes|are)\b)`)

var contractions = map[string]bool{"it": true, "that": true, "there": true, "what": true, "here": true, "who": true, "let": true}

// TestEnglishTextHasNoDanglingPossessive reads the English catalog and
// fails on a possessive that names no noun. ASD-STE100 asks for the noun.
//
// How this could pass wrongly: the catalog could fail to load, or hold no
// strings. The test needs more than 500 of them.
func TestEnglishTextHasNoDanglingPossessive(t *testing.T) {
	b, err := os.ReadFile("locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var cat map[string]any
	if err := json.Unmarshal(b, &cat); err != nil {
		t.Fatal(err)
	}
	n := 0
	for key, v := range cat {
		s, ok := v.(string)
		if !ok || strings.HasPrefix(key, "@") {
			continue
		}
		n++
		for _, m := range danglingPossessive.FindAllStringSubmatch(s, -1) {
			if !contractions[strings.ToLower(m[1])] {
				t.Errorf("ASSERTION: %s: %q has a possessive with no noun (%q)", key, s, m[0])
			}
		}
	}
	if n < 500 {
		t.Fatalf("only %d strings in the catalog: the test proves nothing", n)
	}
}
