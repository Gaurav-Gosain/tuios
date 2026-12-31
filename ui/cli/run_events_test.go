package cli

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestRunStopsAtFailedEvent(t *testing.T) {
	r := start(t, `<tml version="1"><button key="e" on-press="emit('one')">Send</button></tml>`)
	var out strings.Builder
	r.app.events = &out
	r.Press("e")
	if r.app.done || !strings.Contains(out.String(), `"event":"one"`) {
		t.Fatalf("The app missed the first event. Got %q.", out.String())
	}
	reader, writer := io.Pipe()
	_ = reader.Close()
	defer writer.Close()
	r.app.events = writer
	r.Press("e")
	if !r.app.done || !errors.Is(r.app.eventErr, io.ErrClosedPipe) {
		t.Fatalf("The app missed the write failure. Got %v.", r.app.eventErr)
	}
}
