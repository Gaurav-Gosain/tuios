package droid

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Frames is how evenly the app drew while something moved.
type Frames struct {
	Refresh time.Duration
	Shown   int
	Gaps    []time.Duration
}

var layerName = regexp.MustCompile(`(?:RequestedLayerState\{)?(.*?#\d+)`)

// layers returns the names of the app's layers on the screen, the one that it
// draws to first.
func layers(list string) []string {
	var out []string
	for line := range strings.Lines(list) {
		m := layerName.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || !strings.Contains(m[1], pkg+"/") {
			continue
		}
		if strings.Contains(m[1], "SurfaceView[") && strings.Contains(m[1], "(BLAST)") {
			out = slices.Insert(out, 0, m[1])
			continue
		}
		out = append(out, m[1])
	}
	return out
}

// parseFrames reads the answer of SurfaceFlinger: the time of one refresh, and
// for each frame when it was due, shown and ready, in nanoseconds.
func parseFrames(out string) Frames {
	var f Frames
	var last int64
	for line := range strings.Lines(out) {
		parts := strings.Fields(line)
		if len(parts) == 1 && f.Refresh == 0 {
			ns, _ := strconv.ParseInt(parts[0], 10, 64)
			f.Refresh = time.Duration(ns)
		}
		if len(parts) != 3 {
			continue
		}
		shown, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || shown == 0 || shown == 1<<63-1 {
			continue
		}
		f.Shown++
		if last != 0 && shown > last {
			f.Gaps = append(f.Gaps, time.Duration(shown-last))
		}
		last = shown
	}
	return f
}

// late counts the frames that a refresh had to wait for.
func (f Frames) late() int {
	n := 0
	for _, g := range f.Gaps {
		if g > f.Refresh*3/2 {
			n++
		}
	}
	return n
}

// took is the time from the first frame to the last.
func (f Frames) took() time.Duration {
	var all time.Duration
	for _, g := range f.Gaps {
		all += g
	}
	return all
}

func (f Frames) String() string {
	if len(f.Gaps) == 0 {
		return fmt.Sprintf("%d frames, so nothing moves", f.Shown)
	}
	in := slices.Sorted(slices.Values(f.Gaps))
	ms := func(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d)/1e6) }
	return fmt.Sprintf("%d frames in %s ms, refresh %s ms, middle %s ms, 90%% %s ms, 99%% %s ms, worst %s ms, %d late", f.Shown, ms(f.took()), ms(f.Refresh), ms(in[len(in)/2]), ms(in[len(in)*90/100]), ms(in[len(in)*99/100]), ms(in[len(in)-1]), f.late())
}

// Drawn runs do and returns the frames that the app showed in that time.
// Android keeps the last hundred or so.
func (d *Device) Drawn(do func()) Frames {
	d.t.Helper()
	list, _ := d.try("shell", "dumpsys SurfaceFlinger --list | grep -F '"+pkg+"/'")
	all := layers(list)
	for _, l := range all {
		_, _ = d.try("shell", "dumpsys SurfaceFlinger --latency-clear '"+l+"'")
	}
	do()
	var best Frames
	for _, l := range all {
		out, _ := d.try("shell", "dumpsys SurfaceFlinger --latency '"+l+"'")
		if f := parseFrames(out); f.Shown > best.Shown {
			best = f
		}
	}
	return best
}

// Buzzes returns the lines that Android keeps about vibrations of the app. ok
// is false when the device does not say.
func (d *Device) Buzzes() (lines []string, ok bool) {
	d.t.Helper()
	uid := "no number"
	if m := regexp.MustCompile(`(?:userId|appId)=(\d+)`).FindStringSubmatch(d.shell("dumpsys", "package", pkg)); m != nil {
		uid = m[1]
	}
	out, err := d.try("shell", "dumpsys vibrator_manager | grep -E '"+regexp.QuoteMeta(pkg)+"|uid[=: ]+"+uid+"' || true")
	if err != nil {
		return nil, false
	}
	return slices.Collect(strings.Lines(out)), true
}
