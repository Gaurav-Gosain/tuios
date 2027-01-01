//go:build ignore

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

func main() {
	raw, err := os.ReadFile("table.json")
	if err != nil {
		panic(err)
	}
	var rows []struct {
		ID     string  `json:"id"`
		Action *string `json:"action"`
		Name   string  `json:"name"`
		Group  string  `json:"group"`
		Also   string  `json:"also"`
		Hint   string  `json:"hint"`
		Menu   string  `json:"menu"`
		Label  string  `json:"label"`
		When   string  `json:"when"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rows); err != nil {
		panic(err)
	}
	whens := []string{"", "agents", "local", "local daemon", "multifocus"}
	var lines []string
	for _, r := range rows {
		action := r.ID
		if r.Action != nil {
			action = *r.Action
		}
		when := slices.Index(whens, r.When)
		if when < 0 {
			panic("no condition is named " + r.When)
		}
		fields := []string{r.ID, action, r.Name, r.Also, r.Hint, r.Group, r.Menu, r.Label, string(rune('0' + when))}
		if strings.ContainsAny(strings.Join(fields, ""), "\t\n") {
			panic("a tab or a line break in " + r.ID)
		}
		lines = append(lines, strings.Join(fields, "\t"))
	}
	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := w.Write([]byte(strings.Join(lines, "\n"))); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile("table.bin.gz", gz.Bytes(), 0o600); err != nil {
		panic(err)
	}
	fmt.Printf("wrote table.bin.gz: %d gz bytes (%d commands)\n", gz.Len(), len(rows))
}
