package quota

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

type Window struct {
	LastsUntil string  `json:"lasts_until,omitempty"`
	Used       float64 `json:"used_percent"`
	Reset      string  `json:"resets_at,omitempty"`
	Minutes    int     `json:"window_minutes"`
}

type Reading struct {
	Host         string    `json:"host,omitempty"`
	Harness      string    `json:"harness"`
	Model        string    `json:"model,omitempty"`
	Week         *Window   `json:"week,omitempty"`
	Short        *Window   `json:"short,omitempty"`
	At           time.Time `json:"read_at,omitzero"`
	Age          int64     `json:"age_seconds"`
	Stale        bool      `json:"stale,omitempty"`
	Refreshing   bool      `json:"refreshing,omitempty"`
	ResetWindows []int     `json:"reset_windows,omitempty"`
}

var names = map[string]string{"claude-code": "Claude Code", "codex": "Codex", "antigravity": "Antigravity"}

func Supported(h string) bool { return names[h] != "" }

// Name returns the name of the program that a harness ID stands for.
func Name(h string) string { return names[h] }

// Top returns the limit with the most use, the week first when they are equal.
func (r Reading) Top() *Window {
	if r.Week == nil || r.Short != nil && r.Short.Used > r.Week.Used {
		return r.Short
	}
	return r.Week
}

// Period returns the length of the limit in words, such as "5h" or "the week".
func (w *Window) Period() string {
	if w.Minutes <= 0 || w.Minutes >= 10080 {
		return "the week"
	}
	return strings.TrimSuffix(units.Duration(time.Duration(w.Minutes)*time.Minute), " 00m")
}

// Resets returns the local time at which the limit starts again, or "".
func (w *Window) Resets() string {
	if t, err := time.Parse(time.RFC3339, w.Reset); err == nil {
		return t.Local().Format("Jan 2 15:04")
	}
	return w.Reset
}

// Current returns the reading at now, without percentages from past windows.
// Apply it again when displaying cached data or reading an older daemon.
func (r Reading) Current(now time.Time) Reading {
	if r.At.IsZero() {
		return r
	}
	r.Age = max(r.Age, int64(now.Sub(r.At)/time.Second))
	r.Stale = r.Age >= 60
	for _, slot := range []**Window{&r.Week, &r.Short} {
		if w := *slot; w != nil && w.expired(r.At, now) {
			r.ResetWindows = append(slices.Clip(r.ResetWindows), w.Minutes)
			*slot = nil
		}
	}
	return r
}

// ResetText names a window that ended before the next reading arrived.
func ResetText(minutes int) string {
	w := Window{Minutes: minutes}
	if w.Period() == "the week" {
		return "Week reset, no new reading yet"
	}
	return w.Period() + " limit reset, no new reading yet"
}

// Text returns one line with both limits, their resets and the age of the reading.
func (r Reading) Text(now time.Time) string {
	r = r.Current(now)
	label := names[r.Harness]
	if r.Host != "" {
		label = r.Host + "  " + label
	}
	if r.Model != "" {
		label += " " + r.Model
	}
	if r.At.IsZero() {
		if r.Refreshing {
			return label + "  Reading usage. Try again shortly."
		}
		return label + "  Quota unavailable"
	}
	parts := []string{label}
	for _, w := range []*Window{r.Week, r.Short} {
		if w == nil {
			continue
		}
		s := fmt.Sprintf("%g%% of %s used", w.Used, w.Period())
		if reset := w.Resets(); reset != "" {
			s += ", resets " + reset
		}
		if until, err := time.Parse(time.RFC3339, w.LastsUntil); err == nil {
			s += ", lasts until " + until.Local().Format("Jan 2 15:04")
		}
		parts = append(parts, s)
	}
	for _, minutes := range r.ResetWindows {
		parts = append(parts, ResetText(minutes))
	}
	age := units.Waited(r.At.UnixNano(), now) + " ago"
	if r.Stale {
		age = "old reading, " + age
	}
	return strings.Join(append(parts, age), "  ")
}

var harnesses = [...]string{"claude-code", "codex", "antigravity"}

const (
	keep    = 10 * time.Minute
	readFor = 2 * time.Minute
	waitFor = 3 * time.Second
)

// CallTimeout is how long a client waits for the readings.
const CallTimeout = 25 * time.Second

func refreshInterval(h string) time.Duration {
	if h == "claude-code" {
		return keep
	}
	return time.Minute
}

type Cache struct {
	entries [len(harnesses)]entry
}

type entry struct {
	mu         sync.Mutex
	last       time.Time
	rows       []Reading
	refreshing chan struct{}
}

// Plans includes programs with usage data even when no pane runs them.
func (c *Cache) Plans(ctx context.Context) ([]Reading, time.Time) {
	active := make(map[string]bool)
	for _, h := range harnesses {
		active[h] = true
	}
	rows, next := c.collect(ctx, active)
	return sortx.DeleteFunc(rows, func(r Reading) bool { return r.Top() == nil && len(r.ResetWindows) == 0 && !r.Refreshing }), next
}

// Read returns the active readings and the first time any entry can refresh.
func (c *Cache) Read(ctx context.Context, active map[string]bool) ([]Reading, time.Time) {
	return c.collect(ctx, active)
}

func (c *Cache) collect(ctx context.Context, active map[string]bool) ([]Reading, time.Time) {
	var pending []chan struct{}
	for i, h := range harnesses {
		if !active[h] {
			continue
		}
		e := &c.entries[i]
		e.mu.Lock()
		if time.Since(e.last) >= refreshInterval(h) {
			if e.refreshing == nil {
				e.refreshing = make(chan struct{})
				go e.refresh(ctx, h)
			}
			pending = append(pending, e.refreshing)
		}
		e.mu.Unlock()
	}
	if len(pending) > 0 {
		wait, cancel := context.WithTimeout(ctx, waitFor)
		defer cancel()
		for _, done := range pending {
			select {
			case <-done:
			case <-wait.Done():
			}
		}
	}
	var groups [len(harnesses)][]Reading
	var expires [len(harnesses)]time.Time
	for i, h := range harnesses {
		if active[h] {
			groups[i], expires[i] = c.entries[i].snapshot(h)
		}
	}
	rows := slices.Concat(groups[:]...)
	now := time.Now()
	for i, r := range rows {
		rows[i] = r.Current(now)
	}
	var next time.Time
	for _, at := range expires {
		if !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	return rows, next
}

func (e *entry) snapshot(h string) ([]Reading, time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := e.last.Add(refreshInterval(h))
	if e.refreshing != nil {
		next = time.Now().Add(5 * time.Second)
	}
	if len(e.rows) == 0 {
		return []Reading{{Harness: h, Refreshing: e.refreshing != nil}}, next
	}
	return e.rows, next
}

func (e *entry) refresh(ctx context.Context, h string) {
	ctx, cancel := context.WithTimeout(ctx, readFor)
	defer cancel()
	rows := read(ctx, h, e.rows)
	previous := make(map[string]Reading, len(e.rows))
	for _, prev := range e.rows {
		previous[prev.Model] = prev
	}
	for i, row := range rows {
		prev := previous[row.Model]
		if !row.At.After(prev.At) {
			rows[i] = prev
			continue
		}
		for _, w := range []*Window{row.Week, row.Short} {
			if w != nil {
				w.forecast(row.At)
			}
		}
	}
	e.mu.Lock()
	if len(rows) > 0 {
		e.rows = rows
	}
	e.last = time.Now()
	close(e.refreshing)
	e.refreshing = nil
	e.mu.Unlock()
}

func read(ctx context.Context, h string, cached []Reading) []Reading {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	if h == "codex" {
		if rows := liveCodex(ctx, home); len(rows) > 0 || ctx.Err() != nil {
			return rows
		}
		return codexLogs(home, cached)
	}
	args := []string{"agy", "usage"}
	if h == "claude-code" {
		args = []string{"claude", "-p", "/usage", "--strict-mcp-config"}
	}
	cmd := usageCommand(ctx, home, args...)
	data, err := cmd.Output()
	childproc.KillGroup(cmd)
	if err != nil {
		return nil
	}
	return parse(h, ansiRE().ReplaceAllString(string(data), ""))
}

func usageCommand(ctx context.Context, home string, args ...string) *exec.Cmd {
	cmd := childproc.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = home
	childproc.OwnGroup(cmd)
	cmd.WaitDelay = time.Second
	for _, s := range cmd.Environ() {
		if !strings.HasPrefix(s, "TUIOS_") {
			cmd.Env = append(cmd.Env, s)
		}
	}
	return cmd
}

var ansiRE = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile("\x1b\\[[0-9;]*m") })
var modelNameRE = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .()+/-]{0,63}$`) })
var claudeLineRE = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?i)^Current (session|week \(all models\)):\s*([0-9.]+)%`)
})

func parse(h, output string) []Reading {
	var rows []Reading
	now := time.Now()
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.ContainsAny(line, "\x1b\x00\r") || len(line) > 512 {
			continue
		}
		var model, pct, reset string
		var week bool
		if h == "claude-code" {
			m := claudeLineRE().FindStringSubmatch(line)
			if m == nil {
				continue
			}
			pct = m[2]
			week = strings.HasPrefix(strings.ToLower(m[1]), "week")
			if i := strings.Index(strings.ToLower(line), "resets "); i >= 0 {
				reset, _, _ = strings.Cut(line[i+7:], "(")
			}
		} else {
			f := strings.Split(line, "\t")
			if len(f) < 3 {
				continue
			}
			var ok bool
			pct, _, ok = strings.Cut(strings.TrimSpace(f[2]), "%")
			if !ok {
				continue
			}
			model = strings.TrimSpace(f[0])
			if !modelNameRE().MatchString(model) || !strings.ContainsAny(f[1], "0123456789") && !strings.Contains(strings.ToLower(f[1]), "week") {
				continue
			}
			week = strings.Contains(strings.ToLower(f[1]), "week")
			if len(f) > 3 {
				reset = f[3]
			}
		}
		used, err := strconv.ParseFloat(pct, 64)
		if err != nil || !(used >= 0 && used <= 100) {
			continue
		}
		if h == "antigravity" {
			used = 100 - used
		}
		idx := -1
		for pos, r := range rows {
			if r.Model == model {
				idx = pos
				break
			}
		}
		if idx < 0 {
			idx = len(rows)
			rows = append(rows, Reading{Harness: h, Model: model, At: now})
		}
		reset = strings.TrimSpace(reset)
		if resetTime(reset, now).IsZero() && !slices.Contains([]string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}, reset) {
			reset = ""
		}
		w := &Window{Used: used, Reset: reset, Minutes: 300}
		if week {
			w.Minutes = 10080
			rows[idx].Week = w
		} else {
			rows[idx].Short = w
		}
	}
	return rows
}
