package main

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/inspect"
)

func TestInspectPartReportsLostOutput(t *testing.T) {
	tree := inspect.Tree{Root: inspect.Node{ID: "app", Role: "application"}}
	r, w := io.Pipe()
	_ = r.Close()
	defer w.Close()
	if err := writeInspectPart(w, &tree, &tree.Root); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("Expected a closed pipe error. Got %v.", err)
	}
	var out bytes.Buffer
	if err := writeInspectPart(&out, &tree, &tree.Root); err != nil {
		t.Fatal(err)
	}
	if want := "app\n  " + inspect.Line(&tree.Root) + "\n"; out.String() != want {
		t.Errorf("Got %q. Expected %q.", out.String(), want)
	}
}
