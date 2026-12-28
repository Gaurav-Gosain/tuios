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
	// first is when the first frame showed, on the clock of the device.
	first time.Duration
	// slow are the frames from the touch on, when each of them took longer than
	// a movement may. An emulator without a graphics card draws like that.
	slow []time.Duration
}

// since leaves out the frames before a touch, and those that come at a slow,
// steady pace before the first movement and after the last: the dot of an agent
// at work draws all the time, also when nothing else moves.
func (f Frames) since(touch time.Duration) Frames {
	const slow = 45 * time.Millisecond
	at, gaps := f.first, f.Gaps
	var after []time.Duration
	for i, start := 0, f.first; i < len(gaps); i++ {
		if start >= touch {
			after = append(after, gaps[i])
		}
		start += gaps[i]
	}
	for len(gaps) > 0 && (at < touch || gaps[0] >= slow) {
		at += gaps[0]
		gaps = gaps[1:]
	}
	for len(gaps) > 0 && gaps[len(gaps)-1] >= slow {
		gaps = gaps[:len(gaps)-1]
	}
	f.first, f.Gaps, f.Shown = at, gaps, 0
	if len(gaps) > 0 {
		f.Shown = len(gaps) + 1
	} else {
		f.slow = after
	}
	return f
}

var lastTouch = regexp.MustCompile(`lastUserActivityTime=(\d+)`)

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
		if last == 0 {
			f.first = time.Duration(shown)
		}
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
	if len(f.slow) > 0 {
		in := slices.Sorted(slices.Values(f.slow))
		return fmt.Sprintf("%d frames, each slower than 45 ms, middle %.0f ms, worst %.0f ms: this says nothing about the app on a device", len(in)+1, float64(in[len(in)/2])/1e6, float64(in[len(in)-1])/1e6)
	}
	if len(f.Gaps) == 0 {
		return fmt.Sprintf("%d frames, so nothing moves", f.Shown)
	}
	in := slices.Sorted(slices.Values(f.Gaps))
	ms := func(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d)/1e6) }
	return fmt.Sprintf("%d frames in %s ms, refresh %s ms, middle %s ms, 90%% %s ms, 99%% %s ms, worst %s ms, %d late", f.Shown, ms(f.took()), ms(f.Refresh), ms(in[len(in)/2]), ms(in[len(in)*90/100]), ms(in[len(in)*99/100]), ms(in[len(in)-1]), f.late())
}

// Drawn runs do, which touches the screen once, and returns the frames that the
// app showed from that touch on. Android keeps the last hundred or so.
func (d *Device) Drawn(do func()) Frames {
	d.t.Helper()
	list, _ := d.try("shell", "dumpsys SurfaceFlinger --list | grep -F '"+pkg+"/'")
	all := layers(list)
	for _, l := range all {
		_, _ = d.try("shell", "dumpsys SurfaceFlinger --latency-clear '"+l+"'")
	}
	d.touch = -1
	do()
	var best Frames
	for _, l := range all {
		out, _ := d.try("shell", "dumpsys SurfaceFlinger --latency '"+l+"'")
		if f := parseFrames(out); f.Shown > best.Shown {
			best = f
		}
	}
	found := lastTouch.FindStringSubmatch(d.shell("dumpsys", "power"))
	if d.touch < 0 || found == nil {
		return best
	}
	ms, _ := strconv.ParseInt(found[1], 10, 64)
	return best.since(time.Duration(ms)*time.Millisecond - d.touch)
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
