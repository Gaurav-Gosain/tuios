package tuie2e

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// How TestScreenRecordingWritesFramesACastAndMarks could pass wrongly,
// written down before the recorder:
//   - The recorder could write a frame on a timer, not on a paint. The test
//     waits with nothing on the screen changing, and the cast must show a
//     gap of at least that long with no frame in it, and no two frames that
//     are the same.
//   - The fps cap could be ignored, so every paint is a frame. The test sets
//     recording.fps to 5 and types fast; no two frames may be closer than a
//     fifth of a second, and the cast may not run longer than the recording,
//     which it does when paints queue up behind the cap.
//   - A paint inside the cap could be dropped instead of merged, so the last
//     change never reaches the file. The last frame must show the last line
//     the shell printed.
//   - The mark could name a frame that does not show the moment of the key.
//     The marked frame must show the line printed before the mark and not the
//     line printed after it.
//   - The PNG frames could be fewer than the cast frames, or be other sizes.
//     Each cast frame must have one PNG, and all PNGs must be the same size.
//   - The recording could take the wrong screen, for example one pane only.
//     Every cast frame must be the full terminal size and show the dock.
//
// The artifacts are the recording folder itself: the cast, the PNG frames
// and marks.json, and the screen at each step.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with screenRecorder.paint queuing each paint instead of merging it into
//     the frame that waits, the test fails at "paints queue up instead of
//     merging".
//   - with screenRecorder.mark naming the frame after the last one written,
//     the test fails at "marks.json names".
func TestScreenRecordingWritesFramesACastAndMarks(t *testing.T) {
	const cols, rows = 110, 32
	base := t.TempDir()
	writeConfig(t, base, "[notifications]\nduration = 60\n\n[appearance]\nclock_format = \"2006\"\n")
	term := startIn(t, base, startOpts{cols: cols, rows: rows, args: []string{"new", "e2e-screenrec"}})
	killDaemon(t, base)
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	art := artifactDir(t)
	out := filepath.Join(art, "recordings")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	setShotOption(t, term, base, "recording.directory", out)
	setShotOption(t, term, base, "recording.fps", "5")
	if regular, _ := frameFontPaths(); regular != "" {
		setShotOption(t, term, base, "screenshot.font_file", regular)
	}

	began := time.Now()
	if err := term.SendKeys(tuitest.Ctrl('b'), "T", "v"); err != nil {
		t.Fatalf("send leader+T v: %v", err)
	}
	if err := term.WaitForText("[REC]", uiTimeout); err != nil {
		t.Fatalf("the recording badge never showed: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, art, "1-recording")

	typeLine(t, term, "echo first-line")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Count(s.Text(), "first-line") >= 2
	}, uiTimeout); err != nil {
		t.Fatalf("the shell never printed first-line: %v\n%s", err, term.Snapshot())
	}
	const idle = 1500 * time.Millisecond
	pause(t, "the screen must not change for a while, so the cast shows a gap with no frame", idle)

	if err := term.SendKeys(tuitest.Ctrl('b'), "T", "n"); err != nil {
		t.Fatalf("send leader+T n: %v", err)
	}
	if err := term.WaitForText("Mark 1", uiTimeout); err != nil {
		t.Fatalf("the mark was not confirmed: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, art, "2-mark")

	for _, w := range []string{"a", "b", "c", "d", "e", "f"} {
		if err := term.SendKeys(w); err != nil {
			t.Fatal(err)
		}
	}
	typeLine(t, term, " ; echo last-line")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Count(s.Text(), "last-line") >= 2
	}, uiTimeout); err != nil {
		t.Fatalf("the shell never printed last-line: %v\n%s", err, term.Snapshot())
	}
	pause(t, "the last paint must reach the writer before the stop key", 500*time.Millisecond)

	stopped := time.Since(began).Seconds()
	if err := term.SendKeys(tuitest.Ctrl('b'), "T", "v"); err != nil {
		t.Fatalf("send leader+T v: %v", err)
	}
	if err := term.WaitForText("recording is saved", 60*time.Second); err != nil {
		t.Fatalf("the recording was not saved: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, art, "3-saved")
	if strings.Contains(term.Screen().Text(), "[REC]") {
		t.Fatalf("the recording badge stayed after the stop:\n%s", term.Snapshot())
	}

	folders, _ := filepath.Glob(filepath.Join(out, "tuios-recording-*"))
	if len(folders) != 1 {
		t.Fatalf("want one recording folder in %s, got %v", out, folders)
	}
	rec := folders[0]
	header, events := readCast(t, filepath.Join(rec, "screen.cast"))
	if v, _ := header["version"].(float64); v != 2 {
		t.Fatalf("the cast header has version %v, want 2: %v", header["version"], header)
	}
	if w, _ := header["width"].(float64); int(w) != cols {
		t.Fatalf("the cast is %v cells wide, want the terminal's %d", header["width"], cols)
	}
	if h, _ := header["height"].(float64); int(h) != rows {
		t.Fatalf("the cast is %v cells high, want the terminal's %d", header["height"], rows)
	}

	var frames []castEvent
	var marks []castEvent
	markAt := -1
	for _, e := range events {
		switch e.code {
		case "o":
			frames = append(frames, e)
		case "m":
			marks = append(marks, e)
			markAt = len(frames)
		}
	}
	if len(frames) < 3 {
		t.Fatalf("the cast has %d frames, want at least 3", len(frames))
	}
	minGap := 0.2 - 0.02
	longest := 0.0
	for i := 1; i < len(frames); i++ {
		gap := frames[i].t - frames[i-1].t
		if gap < minGap {
			t.Errorf("frames %d and %d are %.3fs apart, closer than the fps cap allows (%.2fs)", i, i+1, gap, 0.2)
		}
		longest = max(longest, gap)
		if frames[i].data == frames[i-1].data {
			t.Errorf("frames %d and %d are the same: a frame was written with no paint", i, i+1)
		}
	}
	if longest < idle.Seconds()-0.3 {
		t.Errorf("the longest gap between frames is %.2fs; the screen did not change for %v, so frames are written without a paint", longest, idle)
	}
	for i, f := range frames {
		if !strings.Contains(f.data, "[REC]") {
			t.Errorf("frame %d has no recording badge, so it is not the whole screen", i+1)
		}
	}
	if end := frames[len(frames)-1].t; end > stopped+0.3 {
		t.Errorf("the cast runs %.2fs, longer than the %.2fs recording: paints queue up instead of merging", end, stopped)
	}
	if last := frames[len(frames)-1].data; !strings.Contains(last, "last-line") {
		t.Errorf("the last frame does not show last-line: a paint inside the cap was dropped")
	}

	if len(marks) != 1 || marks[0].data != "Mark 1" {
		t.Fatalf("the cast has marks %v, want one named Mark 1", marks)
	}
	var marksFile []struct {
		Label string  `json:"label"`
		Frame int     `json:"frame"`
		File  string  `json:"file"`
		Time  float64 `json:"time"`
	}
	body, err := os.ReadFile(filepath.Join(rec, "marks.json"))
	if err != nil {
		t.Fatalf("read marks.json: %v", err)
	}
	if err := json.Unmarshal(body, &marksFile); err != nil || len(marksFile) != 1 {
		t.Fatalf("marks.json is %s, want one mark: %v", body, err)
	}
	mk := marksFile[0]
	if mk.Label != "Mark 1" || mk.Frame != markAt || mk.Frame < 1 || mk.Frame > len(frames) {
		t.Fatalf("marks.json names %+v, want Mark 1 on frame %d of %d", mk, markAt, len(frames))
	}
	marked := frames[mk.Frame-1].data
	if !strings.Contains(marked, "first-line") || strings.Contains(marked, "last-line") || strings.Contains(marked, "Mark 1") {
		t.Errorf("the marked frame %d does not show the screen at the mark key", mk.Frame)
	}
	if _, err := os.Stat(filepath.Join(rec, mk.File)); err != nil {
		t.Errorf("the marked frame file %s: %v", mk.File, err)
	}

	pngs, _ := filepath.Glob(filepath.Join(rec, "frames", "*.png"))
	sort.Strings(pngs)
	if len(pngs) != len(frames) {
		t.Fatalf("%d PNG frames for %d cast frames", len(pngs), len(frames))
	}
	var w0, h0 int
	for i, p := range pngs {
		if want := filepath.Join(rec, "frames", frameName(i+1)); p != want {
			t.Fatalf("frame file %d is %s, want %s", i+1, p, want)
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		_ = f.Close()
		if err != nil {
			t.Fatalf("%s is not a PNG: %v", p, err)
		}
		if i == 0 {
			w0, h0 = cfg.Width, cfg.Height
			if w0 < cols*4 || h0 < rows*8 {
				t.Fatalf("the first frame is %dx%d px, too small for %dx%d cells", w0, h0, cols, rows)
			}
		} else if cfg.Width != w0 || cfg.Height != h0 {
			t.Fatalf("frame %d is %dx%d px, frame 1 is %dx%d", i+1, cfg.Width, cfg.Height, w0, h0)
		}
	}
	t.Logf("%d frames, %dx%d px, mark on frame %d, folder %s", len(frames), w0, h0, mk.Frame, rec)
	alive(t, term, "after a recording")
}

func frameName(n int) string { return fmt.Sprintf("%06d.png", n) }
