package main

import (
	"bytes"
	"os"
	"testing"
)

// TestGeneratedCodeIsCurrent fails when msg/tuios.trp.go differs from what
// trpgen makes of proto/tuios.proto. Run go generate ./msg after a schema or
// generator change.
func TestGeneratedCodeIsCurrent(t *testing.T) {
	src, err := os.ReadFile("../../proto/tuios.proto")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parse(string(src))
	if err != nil {
		t.Fatal(err)
	}
	want, err := generate(f, "tuios.proto")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../msg/tuios.trp.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("msg/tuios.trp.go is stale: run go generate ./msg in trp/")
	}
}
