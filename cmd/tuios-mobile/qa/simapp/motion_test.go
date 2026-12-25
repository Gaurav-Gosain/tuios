package simapp

import (
	"regexp"
	"strconv"
	"testing"
	"time"
)

var frameLine = regexp.MustCompile(`mygo: frame \d+ took ([\d.]+) ms: .*? made \d+ allocations, ([\d.]+) KB`)

// TestTuiosDrawsASheetCheaply: a sheet opens and closes six times over a page with
// agents. No picture of it makes memory for a whole screen, which is what a mask of
// the screen on the CPU does. The limit is on bytes, because a time depends on the
// Mac. Such a mask in each picture made 1288 MB in nine rounds, and the sheet
// stumbled on a phone.
func TestTuiosDrawsASheetCheaply(t *testing.T) {
	a := Start(t, "MYGO_FRAME_STATS=all")
	a.Look("dark", "large")
	a.See("Connect a machine", time.Minute)
	if a.device == "" {
		t.Skip("only the simulator draws with the GPU")
	}
	m := startMachine(t, paired)
	m.busy("billing-split")
	m.prompt("billing-split", "Move the payments out of the billing package.")
	connect(a, m)
	a.See("billing-split", time.Minute)
	time.Sleep(3 * time.Second)
	a.Press("New")
	time.Sleep(time.Second)
	a.Press("Close")
	time.Sleep(time.Second)
	before := len(frameLine.FindAllString(a.Log(), -1))
	for range 6 {
		a.Press("New")
		time.Sleep(700 * time.Millisecond)
		a.Press("Close")
		time.Sleep(700 * time.Millisecond)
	}
	frames := frameLine.FindAllStringSubmatch(a.Log(), -1)[before:]
	screens, all, slow := 0, 0.0, 0
	for _, f := range frames {
		ms, _ := strconv.ParseFloat(f[1], 64)
		kb, _ := strconv.ParseFloat(f[2], 64)
		all += kb / 1024
		if kb > 3*1024 {
			screens++
		}
		if ms > 8.3 {
			slow++
		}
	}
	t.Logf("%d pictures, %.0f MB in all, %d with memory for a screen, %d over 8.3 ms", len(frames), all, screens, slow)
	if len(frames) < 100 {
		t.Fatal("too few pictures to judge the motion")
	}
	if screens > 0 || all > 40 {
		t.Error("a sheet makes a mask of the screen")
	}
}
