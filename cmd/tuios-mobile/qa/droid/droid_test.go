package droid

import "testing"

// TestReadsTheScreen: the driver reads the answer of uiautomator with the words
// that it adds, and finds the place of a button.
func TestReadsTheScreen(t *testing.T) {
	nodes, err := parseScreen(`<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0"><node index="0" text="" class="android.view.View" package="dev.tuios.mobile" content-desc="" clickable="false" enabled="true" bounds="[0,0][1080,2340]"><node index="0" text="Scan &amp; go" class="android.widget.Button" package="dev.tuios.mobile" content-desc="" clickable="true" enabled="true" bounds="[40,100][240,200]" /></node></hierarchy>UI hierchary dumped to: /dev/tty`)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || !nodes[1].is("Scan & go") || !nodes[1].Press {
		t.Fatalf("read %+v", nodes)
	}
	if x, y := nodes[1].At.center(); x != 140 || y != 150 {
		t.Fatalf("the button is at %d, %d", x, y)
	}
	if _, err := parseScreen("ERROR: could not get idle state."); err == nil {
		t.Fatal("an answer without elements reads as a screen")
	}
}

func TestFindsCrashes(t *testing.T) {
	for log, want := range map[string]int{
		"I MyGo: ready\n": 0,
		"E AndroidRuntime: FATAL EXCEPTION: main\nE AndroidRuntime: Process: dev.tuios.mobile, PID: 1\n":       1,
		"E AndroidRuntime: FATAL EXCEPTION: main\nE AndroidRuntime: Process: com.google.android.gms, PID: 1\n": 0,
		"E AndroidRuntime: FATAL EXCEPTION: UiAutomation\nE AndroidRuntime: java.lang.Error\n":                 0,
		"E ActivityManager: ANR in dev.tuios.mobile (dev.tuios.mobile/dev.mygo.MyGoActivity)\n":                1,
		"E ActivityManager: ANR in com.other\n":                                                                0,
		"F libc: Fatal signal 11 (SIGSEGV), code 1 in tid 5 (main), pid 5 (v.tuios.mobile)\n":                  1,
		"F libc: Fatal signal 11 (SIGSEGV), code 1 in tid 5 (main), pid 5 (com.other)\n":                       0,
		"E GoLog: panic: runtime error\n":                                                                      1,
	} {
		if got := crashes(log); len(got) != want {
			t.Errorf("%q: found %q", log, got)
		}
	}
}

func TestJudgesTheKeyboard(t *testing.T) {
	const text, multiLine, capSentences, corrects = 0x1, 0x20000, 0x4000, 0x8000
	for kind, want := range map[int64]int{
		0:                                        0,
		text | multiLine | inputNoSuggestions:    0,
		text:                                     1,
		text | capSentences | corrects:           3,
		text | capSentences | inputNoSuggestions: 1,
	} {
		if got := editorFaults(kind); len(got) != want {
			t.Errorf("inputType 0x%x: %q", kind, got)
		}
	}
}

func TestFindsTheTouchScreen(t *testing.T) {
	const list = "add device 1: /dev/input/event3\n  name:     \"virtio_input_multi_touch_1\"\n  events:\n    ABS (0003): ABS_MT_SLOT           : value 0, min 0, max 9, fuzz 0\n                ABS_MT_POSITION_X     : value 0, min 0, max 32767, fuzz 0\n                ABS_MT_POSITION_Y     : value 0, min 0, max 32766, fuzz 0\n  input props:\n    INPUT_PROP_DIRECT\n"
	m := touchDevice.FindStringSubmatch(list)
	if m == nil || m[1] != "/dev/input/event3" {
		t.Fatalf("found %q", m)
	}
	if x, y := axis.FindStringSubmatch(m[3]), axisY.FindStringSubmatch(m[3]); x == nil || y == nil || x[1] != "32767" || y[1] != "32766" {
		t.Fatalf("the axes are %q and %q", x, y)
	}
}
