package quota

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

type liveWindow struct {
	Used    *float64 `json:"usedPercent"`
	Minutes int      `json:"windowDurationMins"`
	Reset   int64    `json:"resetsAt"`
}

type liveLimit struct {
	ID        string     `json:"limitId"`
	Primary   liveWindow `json:"primary"`
	Secondary liveWindow `json:"secondary"`
}

type limit struct {
	Used    *float64 `json:"used_percent"`
	Minutes int      `json:"window_minutes"`
	Reset   int64    `json:"resets_at"`
}

var limitIDRE = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`) })

type codexLimits map[string]Reading

func (best codexLimits) add(id string, at time.Time, primary, secondary limit) {
	if id == "codex" {
		id = ""
	}
	if id != "" && !limitIDRE().MatchString(id) || !at.After(best[id].At) {
		return
	}
	row := Reading{Harness: "codex", Model: id, At: at}
	for _, v := range []limit{primary, secondary} {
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
	if row.Top() != nil {
		best[id] = row
	}
}

func (best codexLimits) rows() []Reading {
	var rows []Reading
	for _, r := range best {
		rows = append(rows, r)
	}
	sortx.SortFunc(rows, func(a, b Reading) int { return strings.Compare(a.Model, b.Model) })
	return rows
}

func liveCodex(ctx context.Context, home string) []Reading {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := usageCommand(ctx, home, "codex", "app-server")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil
	}
	defer out.Close()
	if err := cmd.Start(); err != nil {
		return nil
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
		childproc.KillGroup(cmd)
	}()
	var reply struct {
		Single liveLimit            `json:"rateLimits"`
		ByID   map[string]liveLimit `json:"rateLimitsByLimitId"`
	}
	if agentproto.ReadCodexRateLimits(ctx, out, in, &reply) != nil {
		return nil
	}
	at := time.Now()
	best := codexLimits{}
	for id, v := range reply.ByID {
		best.add(id, at, limit(v.Primary), limit(v.Secondary))
	}
	v := reply.Single
	best.add(v.ID, at, limit(v.Primary), limit(v.Secondary))
	return best.rows()
}

func codexLogs(home string, cached []Reading) []Reading {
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
	best := codexLimits{}
	for _, r := range cached {
		if !r.At.After(time.Now()) {
			best[r.Model] = r
		}
	}
	for _, log := range logs[:min(32, len(logs))] {
		readRollout(log.path, best)
	}
	return best.rows()
}

func readRollout(path string, best codexLimits) {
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
		if jsonx.Unmarshal(line, &event) != nil || event.Payload.Type != "token_count" || event.At.After(time.Now()) {
			continue
		}
		l := event.Payload.Limits
		best.add(l.ID, event.At, l.Primary, l.Secondary)
	}
}
