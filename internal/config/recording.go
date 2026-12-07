package config

import (
	"os"
	"path/filepath"
	"strings"
)

// RecordingConfig is the [recording] section: how a screen recording takes
// its frames and where it saves them. A recording writes a frame only when
// the screen paints, and at most FPS frames a second: paints that come
// closer together merge into the last one.
type RecordingConfig struct {
	FPS       *int   `toml:"fps"`       // the most frames a second, 1..60 (default: 30)
	Directory string `toml:"directory"` // where recording folders land (default: ~/Pictures/tuios/recordings)
	Frames    *bool  `toml:"frames"`    // write a PNG of each frame after the stop (default: true)
	Badge     *bool  `toml:"badge"`     // show the [REC] badge while recording (default: true)
}

// Recording defaults, one source for the registry and the accessors.
const (
	RecordingDefaultFPS       = 30
	RecordingMinFPS           = 1
	RecordingMaxFPS           = 60
	RecordingDefaultDirectory = "~/Pictures/tuios/recordings"
)

// FramesPerSecond is the effective frame cap.
func (r RecordingConfig) FramesPerSecond() int {
	if r.FPS == nil || *r.FPS == 0 {
		return RecordingDefaultFPS
	}
	return clampRange(*r.FPS, RecordingMinFPS, RecordingMaxFPS)
}

// FramesEnabled reports whether the stop writes a PNG of each frame.
func (r RecordingConfig) FramesEnabled() bool { return r.Frames == nil || *r.Frames }

// BadgeEnabled reports whether the [REC] badge shows while recording.
func (r RecordingConfig) BadgeEnabled() bool { return r.Badge == nil || *r.Badge }

// ResolveDirectory expands the configured folder to an absolute path, with ~
// resolved against the home folder of the process.
func (r RecordingConfig) ResolveDirectory() string {
	dir := strings.TrimSpace(r.Directory)
	if dir == "" {
		dir = RecordingDefaultDirectory
	}
	if after, ok := strings.CutPrefix(dir, "~"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, after)
		}
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}
