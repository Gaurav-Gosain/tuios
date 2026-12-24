package quota

import (
	"bytes"
	"os"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

type limit struct {
	Used    *float64 `json:"used_percent"`
	Minutes int      `json:"window_minutes"`
	Reset   int64    `json:"resets_at"`
}

func codex(home string) []Reading {
	root := os.Getenv("CODEX_HOME")
	if root == "" {
		root = filepath.Join(home, ".codex")
	}
	files, _ := filepath.Glob(filepath.Join(root, "sessions", "*", "*", "*", "*.jsonl"))
	type rollout struct {
		path     string
		modified time.Time
	}
	var logs []rollout
	for _, path := range files {
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			logs = append(logs, rollout{path, info.ModTime()})
		}
	}
	sortx.SortFunc(logs, func(a, b rollout) int { return b.modified.Compare(a.modified) })
	best := Reading{Harness: "codex"}
	for _, log := range logs[:min(32, len(logs))] {
		if log.modified.Before(best.At) {
			break
		}
		readRollout(log.path, &best)
	}
	if best.At.IsZero() {
		return nil
	}
	return []Reading{best}
}

func readRollout(path string, best *Reading) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return
	}
	buf := make([]byte, min(info.Size(), 1<<20))
	if _, err = f.ReadAt(buf, info.Size()-int64(len(buf))); err != nil {
		return
	}
	for len(buf) > 0 {
		i := bytes.LastIndexByte(buf, '\n')
		line := buf[i+1:]
		buf = buf[:max(i, 0)]
		if !bytes.Contains(line, []byte(`"rate_limits"`)) {
			continue
		}
		var event struct {
			At      time.Time `json:"timestamp"`
			Payload struct {
				Type   string `json:"type"`
				Limits struct {
					ID        string `json:"limit_id"`
					Primary   limit  `json:"primary"`
					Secondary limit  `json:"secondary"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		if jsonx.Unmarshal(line, &event) != nil || event.Payload.Type != "token_count" || !event.At.After(best.At) {
			continue
		}
		l := event.Payload.Limits
		if l.ID != "" && l.ID != "codex" {
			continue
		}
		row := Reading{Harness: "codex", At: event.At}
		for _, v := range []limit{l.Primary, l.Secondary} {
			if v.Used == nil || *v.Used < 0 || *v.Used > 100 || v.Minutes <= 0 {
				continue
			}
			w := &Window{Used: *v.Used, Minutes: v.Minutes}
			if v.Reset > 0 {
				w.Reset = time.Unix(v.Reset, 0).UTC().Format(time.RFC3339)
			}
			if v.Minutes == 10080 {
				row.Week = w
			} else if v.Minutes < 10080 {
				row.Short = w
			}
		}
		if row.Week != nil || row.Short != nil {
			*best = row
			return
		}
	}
}
