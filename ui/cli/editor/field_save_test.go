package editor

import (
	"bytes"
	"strings"
	"testing"

	"tuios.dev/ui"
)

func TestSaveCurrentField(t *testing.T) {
	var disk []byte
	e, h := host(t, Options{Source: idea2(t, "shop"), Save: func(_ string, src []byte) error { disk = bytes.Clone(src); return nil }}, 110, 36)
	click(t, h, "Good morning")
	h.Press("enter")
	h.Type("Canal Coffee")
	has(t, h, "editing")
	h.Press("ctrl+s")
	if e.typing != nil || !bytes.Contains(disk, []byte("Canal Coffee")) {
		t.Fatalf("saved %s", disk)
	}
	click(t, h, "Cups by hour")
	h.Press("enter")
	h.Type("12")
	has(t, h, "editing")
	h.Press("ctrl+s")
	if e.grid == nil || e.grid.f != nil || !bytes.Contains(disk, []byte(`"cups":12`)) {
		t.Fatalf("saved %s", disk)
	}
	before := disk
	h.Type("no")
	h.Press("ctrl+s")
	has(t, h, "Type a number")
	if !bytes.Equal(before, disk) || e.grid.f == nil {
		t.Fatal("save discarded or wrote an invalid field")
	}
	h.Press("esc")
	h.Send(ui.Event{Kind: ui.PasteEvent, Text: "time\tcups\n8 am\t19\n9 am\t34"})
	h.Press("ctrl+s")
	if !e.pasting() || !bytes.Equal(before, disk) || strings.Contains(h.Text(), "Each change is saved") {
		t.Fatal(h.Text())
	}
	has(t, h, "preview")
}

func TestSaveButtonMessage(t *testing.T) {
	e, h := pressHost(t)
	click(t, h, "Show a message")
	h.Type("Start whisking")
	h.Press("ctrl+s")
	onPress(t, e, "say('Start whisking')")
}
