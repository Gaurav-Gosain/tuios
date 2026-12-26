package droid

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

const (
	windowOfApp   = "  Window #2 Window{4c u0 dev.tuios.mobile/dev.mygo.MyGoActivity}:\n    mDisplayId=0\n    mOwnerUid=10201 showForAllUsers=false package=dev.tuios.mobile appop=NONE\n    mAttrs={(0,0)(fillxfill) sim={adjust=resize} ty=BASE_APPLICATION fmt=TRANSPARENT}\n"
	windowOfBar   = "  Window #0 Window{1a u0 StatusBar}:\n    mOwnerUid=10100 showForAllUsers=true package=com.android.systemui appop=NONE\n    mAttrs={(0,0)(fillx48) ty=STATUS_BAR fmt=TRANSLUCENT}\n"
	windowOfApp2  = "  Window #3 Window{5d u0 com.other/com.other.Main}:\n    mOwnerUid=10300 showForAllUsers=false package=com.other appop=NONE\n    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION}\n"
	windowOfShade = "  Window #1 Window{7e u0 NotificationShade}:\n    mOwnerUid=10100 showForAllUsers=true package=com.android.systemui appop=NONE\n    mAttrs={(0,0)(fillxfill) ty=NOTIFICATION_SHADE}\n"
)

// TestSeesOtherApps: a picture of a lent device waits until nothing but the
// app and the bars of Android shows.
func TestSeesOtherApps(t *testing.T) {
	for name, c := range map[string]struct {
		windows string
		others  int
		fails   bool
	}{
		"alone":        {windowOfBar + windowOfApp, 0, false},
		"beside":       {windowOfBar + windowOfApp2 + windowOfApp, 1, false},
		"home behind":  {windowOfBar + windowOfApp + windowOfApp2, 0, false},
		"other behind": {windowOfBar + windowOfApp + strings.ReplaceAll(windowOfApp2, "com.other", "com.third"), 1, false},
		"notices":      {windowOfShade + windowOfApp, 1, false},
		"other app":    {windowOfBar + windowOfApp2, 1, false},
		"home screen":  {windowOfBar, 0, true},
		"nothing said": {"", 0, true},
		"no owner":     {"  Window #0 Window{1a u0 X}:\n", 0, true},
	} {
		others, err := strangers(c.windows, "com.other")
		if len(others) != c.others || (err != nil) != c.fails {
			t.Errorf("%s: %q, %v", name, others, err)
		}
	}
}

func TestSeesWhatIsInFront(t *testing.T) {
	for line, want := range map[string]bool{
		"  mCurrentFocus=Window{4c u0 dev.tuios.mobile/dev.mygo.MyGoActivity}":                                                                         true,
		"  mCurrentFocus=Window{4c u0 dev.tuios.mobile.next/dev.mygo.MyGoActivity}":                                                                    false,
		"  mCurrentFocus=Window{9 u0 com.google.android.permissioncontroller/com.android.permissioncontroller.permission.ui.GrantPermissionsActivity}": true,
		"  mCurrentFocus=Window{7e u0 NotificationShade}":                                                                                              false,
		"  mCurrentFocus=null": false,
		"":                     false,
	} {
		if focused(line) != want {
			t.Errorf("%q: %t", line, !want)
		}
	}
}

func TestCoversTheBars(t *testing.T) {
	const bars = "  InsetsSource id=1 type=statusBars frame=[0,0][100,10] visible=true flags=\n  InsetsSource id=2 type=navigationBars frame=[0,90][100,100] visible=true\n"
	const keys = "  InsetsSource id=3 type=ime frame=[0,60][100,100] visible=true\n"
	if _, err := privateParts("", false); err == nil {
		t.Error("no status bar, and still a picture")
	}
	if _, err := privateParts(bars, true); err == nil {
		t.Error("a keyboard with no place, and still a picture")
	}
	old, err := privateParts("InsetsSource type=ITYPE_STATUS_BAR frame=[0,0][100,10] visible=true", false)
	if err != nil || len(old) != 1 {
		t.Errorf("an older Android: %v, %v", old, err)
	}
	hide, err := privateParts(bars+keys, true)
	if err != nil || len(hide) != 3 {
		t.Fatalf("%v, %v", hide, err)
	}
	from := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for i := range from.Pix {
		from.Pix[i] = 255
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, from); err != nil {
		t.Fatal(err)
	}
	covered, err := cover(picture.Bytes(), hide)
	if err != nil {
		t.Fatal(err)
	}
	to, err := png.Decode(bytes.NewReader(covered))
	if err != nil {
		t.Fatal(err)
	}
	for y, black := range map[int]bool{5: true, 30: false, 70: true, 95: true} {
		r, _, _, _ := color.RGBAModel.Convert(to.At(50, y)).RGBA()
		if (r == 0) != black {
			t.Errorf("line %d is black: %t", y, !black)
		}
	}
}

func TestKnowsThePackageOfTheFile(t *testing.T) {
	manifest := func(name string) []byte {
		out := []byte{9, 9, byte(len(name)), 0}
		for _, c := range utf16.Encode([]rune(name)) {
			out = append(out, byte(c), byte(c>>8))
		}
		return append(out, 0, 0, 9)
	}
	if !hasName(manifest(lentPackage), lentPackage) {
		t.Error("the package is not found")
	}
	for _, other := range []string{"dev.tuios.mobile", "dev.tuios.mobile.next", lentPackage + ".files"} {
		if hasName(manifest(other), lentPackage) {
			t.Errorf("%s passes for the package of the test", other)
		}
	}
}

func TestReadsTheFrames(t *testing.T) {
	f := parseFrames("16666666\n0\t0\t0\n1\t100000000\t2\n1\t116666666\t2\n1\t166666666\t2\n1\t9223372036854775807\t2\n")
	if len(f.Gaps) != 2 || f.Gaps[1] != 50*time.Millisecond || f.late() != 1 {
		t.Fatalf("%+v", f)
	}
	names := layers("dev.tuios.mobile/dev.mygo.MyGoActivity#55\nRequestedLayerState{SurfaceView[dev.tuios.mobile/dev.mygo.MyGoActivity](BLAST)#60 parentId=59}\ncom.other/x#1\n")
	if len(names) != 2 || names[0] != "SurfaceView[dev.tuios.mobile/dev.mygo.MyGoActivity](BLAST)#60" {
		t.Fatalf("%q", names)
	}
}

func TestFindsThePlaceOnATurnedScreen(t *testing.T) {
	for quarters, want := range [][2]float64{{0.25, 0.1}, {0.9, 0.25}, {0.75, 0.9}, {0.1, 0.75}} {
		x, y := unturn(500, 100, 2000, 1000, quarters)
		if math.Abs(x-want[0]) > 0.001 || math.Abs(y-want[1]) > 0.001 {
			t.Errorf("turned by %d: %g, %g", quarters, x, y)
		}
	}
}

func TestReadsWhyTheAppEnded(t *testing.T) {
	const info = "  ApplicationExitInfo #0:\n    timestamp=2026-01-01 10:00:00.000 pid=11 realUid=1 user=0\n    process=a reason=10 (USER REQUESTED) subreason=0 (UNKNOWN) status=0\n  ApplicationExitInfo #1:\n    timestamp=2026-01-01 09:00:00.000 pid=12 realUid=1 user=0\n    process=a reason=5 (APP CRASH(NATIVE)) subreason=0 (UNKNOWN) status=0\n"
	if got := ends(info); len(got) != 1 || got[0] != "Android ended the app (process 12): APP CRASH(NATIVE)" {
		t.Fatalf("%q", got)
	}
}

func TestPlansOnlyKnownSteps(t *testing.T) {
	if got := plan(true, false); got[len(got)-1].name != "close-pane" {
		t.Errorf("the quick part ends with %s", got[len(got)-1].name)
	}
	for _, s := range plan(true, true) {
		if s.name == "camera" || s.name == "background" {
			t.Errorf("the step %s runs on the device of a person", s.name)
		}
	}
	one, two := part(plan(false, true), "1"), part(plan(false, true), "2")
	if len(one)+len(two) != len(steps)+3 || two[2].name != "pane" || len(part(plan(false, false), "2")) != len(plan(false, false)) {
		t.Errorf("the halves have %d and %d steps", len(one), len(two))
	}
	if got := named(smokeSteps); got[0].name != "start" || len(got) != 5 {
		t.Errorf("the smoke run has %d steps", len(got))
	}
	if len(plan(false, true)) != len(steps) {
		t.Error("the full walk leaves out a step")
	}
}

func TestLaysTheScreenOnItsSide(t *testing.T) {
	for _, c := range [][4]int{{1, 2400, 3392, 1}, {3, 2400, 3392, 3}, {0, 2400, 3392, 1}, {0, 1920, 1280, 0}, {1, 1920, 1280, 2}} {
		if got := onItsSide(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("turn %d of %dx%d: %d", c[0], c[1], c[2], got)
		}
	}
}

// TestLeavesOutTheRest: the frames before a touch and the slow dots around a
// movement do not count, and a stop in the movement does.
func TestLeavesOutTheRest(t *testing.T) {
	ms := func(in ...int) (out []time.Duration) {
		for _, n := range in {
			out = append(out, time.Duration(n)*time.Millisecond)
		}
		return out
	}
	f := Frames{Refresh: 16 * time.Millisecond, first: time.Second, Gaps: ms(16, 16, 640, 50, 50, 16, 16, 90, 16, 50, 50)}
	got := f.since(time.Second + 700*time.Millisecond)
	if want := ms(16, 16, 90, 16); !slices.Equal(got.Gaps, want) || got.Shown != 5 || got.late() != 1 {
		t.Errorf("got %v with %d frames and %d late, want %v", got.Gaps, got.Shown, got.late(), want)
	}
	if got := (Frames{first: time.Second, Gaps: ms(50, 50)}).since(0); got.Shown != 0 || !strings.HasPrefix(got.String(), "3 frames, each slower than 45 ms") {
		t.Errorf("%d frames move, want none: %s", got.Shown, got)
	}
}
