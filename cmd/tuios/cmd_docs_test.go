package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/fang"
	"github.com/spf13/cobra"
)

func TestCmdDocsDecodedOnlyWhenAsked(t *testing.T) {
	if cmdDocsDecoded.Load() {
		t.Skip("docs already decoded by an earlier test in this process")
	}
	_ = newRootCommand()
	if cmdDocsDecoded.Load() {
		t.Fatal("newRootCommand decoded cmddocs.bin.gz before help was asked")
	}
	for _, args := range [][]string{{"--version"}, {"completion", "bash"}} {
		root := newRootCommand()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(args)
		if err := fang.Execute(context.Background(), root, fang.WithVersion("test"), fang.WithBeforeHelp(applyCmdDoc)); err != nil {
			t.Fatalf("execute %v: %v", args, err)
		}
		if cmdDocsDecoded.Load() {
			t.Fatalf("execute %v decoded cmddocs.bin.gz before help was asked", args)
		}
	}
}

func TestCmdDocsMatchSourceJSON(t *testing.T) {
	raw, err := os.ReadFile("cmd_docs.json")
	if err != nil {
		t.Fatalf("read cmd_docs.json: %v", err)
	}
	var want map[string]cmdDocText
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse cmd_docs.json: %v", err)
	}
	root := newRootCommand()
	applyCmdDocsTree(root)
	got := map[string]cmdDocText{}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Long != "" || c.Example != "" {
			got[c.CommandPath()] = cmdDocText{Long: c.Long, Example: c.Example}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	for path, w := range want {
		g, ok := got[path]
		if !ok {
			t.Errorf("command %q in cmd_docs.json missing from command tree", path)
			continue
		}
		if g.Long != w.Long {
			t.Errorf("command %q Long differs", path)
		}
		if g.Example != w.Example {
			t.Errorf("command %q Example differs", path)
		}
	}
}

func TestRootHelpShowsTutorBeforeDebugging(t *testing.T) {
	root := newRootCommand()
	applyCmdDoc(root)
	examples := bytes.Split([]byte(root.Example), []byte("\n\n"))
	if len(examples) < 2 || !bytes.HasSuffix(examples[1], []byte("tuios tutor basics")) {
		t.Fatalf("the second example should open the basic lessons: %s", root.Example)
	}
}
