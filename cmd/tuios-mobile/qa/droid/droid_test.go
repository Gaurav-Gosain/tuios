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
	log := "I MyGo: ready\nE AndroidRuntime: FATAL EXCEPTION: main\nE ActivityManager: ANR in dev.tuios.mobile\nE ActivityManager: ANR in com.other\n"
	if got := crashes(log); len(got) != 2 {
		t.Fatalf("found %q", got)
	}
}
