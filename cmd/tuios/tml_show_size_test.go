package main

import (
	"io"
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestShowSeesCommandsInLargeDocuments(t *testing.T) {
	const page = `<tml version="1"><data bind="state.x" cmd="date"/><text>Today</text></tml>`
	for _, size := range []int{tml.DefaultLimits().DocBytes + 1, tml.PersonLimits().DocBytes, tml.PersonLimits().DocBytes + 1} {
		src := []byte(page + strings.Repeat(" ", size-len(page)))
		doc, err := checkedTMLDocument("day.tml", src, io.Discard)
		if size > tml.PersonLimits().DocBytes {
			if err == nil {
				t.Fatalf("The checker accepted %d bytes.", size)
			}
		} else if err != nil || doc == nil || !tml.HasCommands(doc) {
			t.Fatalf("The checker missed the command in %d bytes. Error %v.", size, err)
		}
	}
}
