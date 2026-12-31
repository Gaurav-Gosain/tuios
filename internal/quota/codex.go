package quota

import (
	"bytes"
	"context"
	"hash/maphash"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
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

var (
	limitIDREOnce sync.Once
	limitIDREVal  *regexp.Regexp
)

func limitIDRE() *regexp.Regexp {
	limitIDREOnce.Do(func() {
		limitIDREVal = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	})
	return limitIDREVal
}

type codexLimits map[string]Reading

func (best codexLimits) add(id string, at time.Time, primary, secondary limit, unverified bool) {
	if id == "codex" {
		id = ""
	}
	if id != "" && !limitIDRE().MatchString(id) || !at.After(best[id].At) {
		return
	}
	row := Reading{Harness: "codex", Model: id, At: at, Unverified: unverified}
	for _, v := range []limit{primary, secondary} {
		if v.Used == nil || *v.Used < 0 || *v.Used > 100 || v.Minutes <= 0 {
			continue
		}
		w := &Window{Used: *v.Used, Minutes: v.Minutes}
		if v.Reset > 0 {
			w.Reset = time.Unix(v.Reset, 0).UTC().Format(time.RFC3339)
		}
		w.forecast(at)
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
	sort.Slice(rows, func(i, j int) bool { return rows[i].Model < rows[j].Model })
	return rows
}

type codexScope struct {
	root         string
	account      uint64
	identityLost bool
}

var accountSeed = maphash.MakeSeed()

func codexRoot(home string) string {
	root := os.Getenv("CODEX_HOME")
	if root == "" {
		root = ".codex"
	}
	if !filepath.IsAbs(root) {
		root = filepath.Join(home, root)
	}
	return filepath.Clean(root)
}

func liveCodex(ctx context.Context, home, root string) (codexLimits, uint64) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := usageCommand(ctx, home, "codex", "app-server")
	cmd.Env = append(cmd.Env, "CODEX_HOME="+root)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, 0
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0
	}
	defer out.Close()
	stop := context.AfterFunc(ctx, func() { _ = out.Close() })
	defer stop()
	if err := cmd.Start(); err != nil {
		return nil, 0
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
	var profile struct {
		User    string `json:"userId"`
		Account *struct {
			Workspace string `json:"workspaceName"`
		} `json:"account"`
	}
	err = agentproto.ReadCodexRateLimits(out, in, &reply, &profile)
	var account uint64
	if profile.User != "" && profile.Account != nil {
		account = maphash.String(accountSeed, profile.User+"\x00"+profile.Account.Workspace)
	}
	if err != nil {
		return nil, account
	}
	at := time.Now()
	best := codexLimits{}
	for id, v := range reply.ByID {
		best.add(id, at, limit(v.Primary), limit(v.Secondary), false)
	}
	v := reply.Single
	best.add(v.ID, at, limit(v.Primary), limit(v.Secondary), false)
	return best, account
}

func (e *entry) readCodex(ctx context.Context, home string) ([]Reading, codexScope) {
	root := codexRoot(home)
	live, account := liveCodex(ctx, home, root)
	scope := codexScope{root: root, account: account}
	if len(live) == 0 && account == 0 && root == e.scope.root {
		scope.account = e.scope.account
		scope.identityLost = true
	}
	cached := e.rows
	if e.scope.root != "" && (root != e.scope.root || scope.account != e.scope.account) {
		cached = nil
	}
	var missing []Reading
	for _, r := range cached {
		if _, ok := live[r.Model]; ok || r.At.After(time.Now()) {
			continue
		}
		if len(live) > 0 && r.Unverified && e.confirmed[r.Model].At.IsZero() {
			continue
		}
		if account == 0 {
			r.Unverified = true
			r.Stale = scope.identityLost
		}
		r.EarlyReset, r.UsageFell = 0, 0
		missing = append(missing, r)
	}
	if len(live) == 0 {
		return codexLogs(ctx, root, missing).rows(), scope
	}
	if len(missing) > 0 {
		fallback := codexLogs(ctx, root, missing)
		for _, r := range missing {
			live[r.Model] = fallback[r.Model]
		}
	}
	return live.rows(), scope
}

func codexLogs(ctx context.Context, root string, cached []Reading) codexLimits {
	type rollout struct {
		path     string
		modified time.Time
	}
	var logs []rollout
	sessions := filepath.Join(root, "sessions")
	_ = filepath.WalkDir(sessions, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || path == sessions {
			return nil
		}
		rel, err := filepath.Rel(sessions, path)
		if err != nil {
			return nil
		}
		depth := strings.Count(rel, string(filepath.Separator))
		if d.IsDir() && depth >= 3 {
			return filepath.SkipDir
		}
		if depth == 3 && strings.HasSuffix(d.Name(), ".jsonl") && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
				logs = append(logs, rollout{path, info.ModTime()})
			}
		}
		return nil
	})
	sort.Slice(logs, func(i, j int) bool { return logs[j].modified.Before(logs[i].modified) })
	best := codexLimits{}
	for _, r := range cached {
		if !r.At.After(time.Now()) {
			best[r.Model] = r
		}
	}
	for _, log := range logs[:min(32, len(logs))] {
		if ctx.Err() != nil {
			break
		}
		readRollout(ctx, log.path, best)
	}
	return best
}

func readRollout(ctx context.Context, path string, best codexLimits) {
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
	for len(buf) > 0 && ctx.Err() == nil {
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
		best.add(l.ID, event.At, l.Primary, l.Secondary, true)
	}
}
