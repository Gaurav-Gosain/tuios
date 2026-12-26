package config

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
)

func TestParseKeybindTable(t *testing.T) {
	if got := parseKeybindTable(""); len(got) != 0 {
		t.Fatalf("parseKeybindTable(\"\") = %v, want empty map", got)
	}
	got := parseKeybindTable("open_settings\t,\nsplit_vertical\t|\t\\\nempty_action")
	if !slices.Equal(got["open_settings"], []string{","}) {
		t.Errorf("open_settings = %v", got["open_settings"])
	}
	if !slices.Equal(got["split_vertical"], []string{"|", "\\"}) {
		t.Errorf("split_vertical = %v", got["split_vertical"])
	}
	if v, ok := got["empty_action"]; !ok || len(v) != 0 {
		t.Errorf("empty_action = %v, ok=%v", v, ok)
	}
}

func TestStaticOptionStringsMatchConstants(t *testing.T) {
	wantDesc := map[string]string{
		"appearance.max_fps": fmt.Sprintf("Highest frame rate tuios draws at. Your terminal and monitor can show fewer frames. "+
			"A value above what they can show does not make tuios smoother. "+
			"0 uses %d. auto uses the refresh rate of your display. The range is %d to %d.",
			DefaultFPS, MinConfiguredFPS, MaxFPSCap),
		"pip.width":  fmt.Sprintf("Width of the picture-in-picture view, border included: cells (%d to %d) or percent of the pane area (30%%)", PiPMinWidth, PiPMaxWidth),
		"pip.height": fmt.Sprintf("Height of the picture-in-picture view, border included: cells (%d to %d) or percent of the pane area (30%%)", PiPMinHeight, PiPMaxHeight),
	}
	wantDef := map[string]string{
		"pip.width":  strconv.Itoa(PiPDefaultWidth),
		"pip.height": strconv.Itoa(PiPDefaultHeight),
	}
	for _, o := range Options() {
		if want, ok := wantDesc[o.Path]; ok && o.Description != want {
			t.Errorf("%s description = %q, want %q", o.Path, o.Description, want)
		}
		if want, ok := wantDef[o.Path]; ok && o.Default != want {
			t.Errorf("%s default = %q, want %q", o.Path, o.Default, want)
		}
	}
}

func TestKeybindTableSlices(t *testing.T) {
	tab := parseKeybindTable("a\tx\t\ny\tz\n\nunbound\nlast\t\n")
	if tab["unbound"] == nil || !slices.Equal(tab["a"], []string{"x", ""}) || !slices.Equal(tab["last"], []string{""}) {
		t.Fatalf("unexpected empty bindings in %v", tab)
	}
	tab["a"] = append(tab["a"], "new")
	tab["unbound"] = append(tab["unbound"], "first")
	if !slices.Equal(tab["y"], []string{"z"}) || !slices.Equal(tab["last"], []string{""}) {
		t.Fatalf("append changed another binding in %v", tab)
	}
}
