package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func TestPlayPageFillsEveryPlaceholder(t *testing.T) {
	examples, err := readExamples("../../../../tml/testdata/examples")
	if err != nil || len(examples) == 0 {
		t.Fatalf("readExamples: %d examples, %v", len(examples), err)
	}
	if examples[0].Name != "dashboard" {
		t.Errorf("the first example is %q, want dashboard", examples[0].Name)
	}
	html := playPage(examples)
	if m := regexp.MustCompile(`\{\{[A-Z]+\}\}`).FindString(html); m != "" {
		t.Fatalf("the page still holds %s", m)
	}
	if strings.Contains(html, "</tml>") {
		t.Error("an example closes a tag inside the script element")
	}
	var cat []struct {
		Name       string `json:"name"`
		Attributes []struct {
			Name string `json:"name"`
		} `json:"attributes"`
	}
	if err := json.Unmarshal([]byte(catalog()), &cat); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range cat {
		if e.Name == "stat" {
			for _, a := range e.Attributes {
				found = found || a.Name == "value"
			}
		}
	}
	if !found {
		t.Error("the catalog has no value attribute on stat")
	}
}
