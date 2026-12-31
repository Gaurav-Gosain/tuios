package main

import (
	"errors"
	"io"
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestRunnerListsLargeDesignCommands(t *testing.T) {
	const page = `<tml version="1"><data bind="state.x" cmd="date"/><text>Today</text></tml>`
	src := []byte(page + strings.Repeat(" ", tml.PersonLimits().DocBytes-len(page)))
	var out strings.Builder
	if err := listCommands(&out, src); err != nil || out.String() != "data \"date\"\n" {
		t.Fatalf("The app printed %q. Error %v.", out.String(), err)
	}
	if err := listCommands(io.Discard, append(src, ' ')); err == nil {
		t.Fatal("The app accepted an oversized document.")
	}
	r, w := io.Pipe()
	_ = r.Close()
	defer w.Close()
	if err := listCommands(w, src); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("The app lost the output error. Got %v.", err)
	}
}
