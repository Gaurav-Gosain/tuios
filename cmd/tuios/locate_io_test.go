package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Gaurav-Gosain/tuios/internal/locate"
)

func TestLocateReportsStreamErrors(t *testing.T) {
	hits := make(chan locate.Hit, 3)
	src := io.MultiReader(strings.NewReader("main.go:2: first\nmain.go:3: second\n"), iotest.ErrReader(io.ErrUnexpectedEOF))
	err := readLocations(src, io.Discard, hits)
	if !errors.Is(err, io.ErrUnexpectedEOF) || len(hits) != 2 {
		t.Fatalf("The reader returned %v and %d locations.", err, len(hits))
	}
	hits = make(chan locate.Hit, 3)
	pr, pw := io.Pipe()
	_ = pr.Close()
	defer pw.Close()
	err = readLocations(strings.NewReader("main.go:2: first\nmain.go:3: second\n"), pw, hits)
	if !errors.Is(err, io.ErrClosedPipe) || len(hits) != 2 {
		t.Fatalf("The writer returned %v and %d locations.", err, len(hits))
	}
}

func TestLocateSkipsTheTailOfALongLine(t *testing.T) {
	input := strings.Repeat("x", 32<<10) + "a.go:1: tail\nb.go:2: final"
	var output bytes.Buffer
	hits := make(chan locate.Hit, 3)
	if err := readLocations(strings.NewReader(input), &output, hits); err != nil {
		t.Fatal(err)
	}
	if output.String() != input || len(hits) != 1 || (<-hits).Path != "b.go" {
		t.Fatal("The reader changed the output or chose the wrong location.")
	}
}
