package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/inspect"
)

type inspectTestFeed struct {
	inspect.Source
	names []string
}

func (s *inspectTestFeed) Tree(context.Context) (inspect.Tree, error) {
	if len(s.names) == 0 {
		return inspect.Tree{}, io.EOF
	}
	tree := inspect.Tree{Root: inspect.Node{ID: "app", Name: s.names[0]}}
	s.names = s.names[1:]
	return tree, nil
}

func (s *inspectTestFeed) Watch(ctx context.Context, _ string) (inspect.Tree, error) {
	return s.Tree(ctx)
}

func TestInspectWatchWritesOneJSONLinePerUpdate(t *testing.T) {
	src := &inspectTestFeed{names: []string{"old", "first\nname", "second"}}
	var buf bytes.Buffer
	if err := inspectWatch(t.Context(), &buf, io.Discard, src, 2, true); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("Expected two lines. Got %q.", buf.String())
	}
	for i, want := range []string{"first\nname", "second"} {
		var rec struct {
			Hash    string           `json:"hash"`
			Changes []inspect.Change `json:"changes"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Hash == "" || len(rec.Changes) != 1 || rec.Changes[0].To != want {
			t.Errorf("Unexpected update %d. Got %+v.", i, rec)
		}
	}
}
