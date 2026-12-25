package agentchart

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"tuios.dev/tml"
	"tuios.dev/tml/rows"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type table struct {
	cols  []string
	rows  []record
	x     int
	y, by []int
}

type record struct {
	at    int64
	cells []string
}

func readTable(data json.RawMessage) *table {
	s, quoted := string(bytes.TrimSpace(data)), false
	if strings.HasPrefix(s, "\"") {
		quoted = true
		if jsonx.Unmarshal(data, &s) != nil {
			return nil
		}
		s = strings.TrimSpace(strings.TrimPrefix(s, "\xef\xbb\xbf"))
	}
	t := &table{}
	var all [][]string
	switch {
	case strings.HasPrefix(s, "["):
		t.cols, all = readRecords([]byte(s))
	case quoted && !strings.HasPrefix(s, "PK"):
		r, err := rows.ParseHeader(unpipe(s), true)
		if err != nil || len(r.HeaderRow) != len(r.Columns) {
			return nil
		}
		t.cols, all = r.HeaderRow, r.Rows
	}
	if len(all) == 0 || len(all) > MaxPoints {
		return nil
	}
	for i, c := range t.cols {
		t.cols[i] = strings.TrimSpace(c)
		if slices.Contains(t.cols[:i], t.cols[i]) {
			return nil
		}
	}
	for _, r := range all {
		for i := range r {
			r[i] = strings.TrimSpace(r[i])
		}
		t.rows = append(t.rows, record{cells: r})
	}
	return t
}

func readRecords(data []byte) (cols []string, all [][]string) {
	var recs []map[string]any
	if jsonx.Unmarshal(data, &recs) != nil {
		return nil, nil
	}
	set := map[string]int{}
	for _, r := range recs {
		for k := range r {
			if _, added := index(set, k); added {
				cols = append(cols, k)
			}
		}
	}
	if len(recs)*len(cols) > maxCells {
		return nil, nil
	}
	sort.Strings(cols)
	for _, r := range recs {
		row := make([]string, len(cols))
		for i, k := range cols {
			row[i] = tml.Stringify(r[k])
		}
		all = append(all, row)
	}
	return cols, all
}

func unpipe(s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) < 3 || !strings.Contains(lines[0], "|") || !strings.Contains(lines[1], "-") || strings.Trim(lines[1], " |-:+\r") != "" {
		return s
	}
	lines = slices.Delete(lines, 1, 2)
	for i, l := range lines {
		l = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(l), "|"), "|")
		lines[i] = strings.ReplaceAll(l, "|", "\t")
	}
	return strings.Join(lines, "\n")
}

func (t *table) cast(q *request) bool {
	used := make([]bool, len(t.cols))
	take := func(names []string, to *[]int) bool {
		for _, name := range names {
			i := slices.Index(t.cols, strings.TrimSpace(name))
			if i < 0 || used[i] {
				return false
			}
			used[i], *to = true, append(*to, i)
		}
		return true
	}
	var x []int
	if q.X != "" && !take([]string{q.X}, &x) || !take(q.By, &t.by) || !take(q.Y, &t.y) {
		return false
	}
	for i := range t.cols {
		switch {
		case used[i] || len(q.Y) > 0 && q.X != "":
		case len(q.Y) == 0 && t.numbers(i):
			t.y = append(t.y, i)
		default:
			x = append(x, i)
		}
	}
	if len(x) != 1 || len(t.y) == 0 {
		return false
	}
	t.x = x[0]
	return true
}

func (t *table) numbers(col int) bool {
	n := 0
	for _, r := range t.rows {
		if r.cells[col] == "" {
			continue
		}
		if _, _, ok := number(r.cells[col]); !ok {
			return false
		}
		n++
	}
	return n > 0
}

func (t *table) seriesName(row []string, y int) string {
	if len(t.by) == 0 {
		return t.cols[y]
	}
	name := row[t.by[0]]
	for _, b := range t.by[1:] {
		name += " · " + row[b]
	}
	if len(t.y) > 1 {
		name += " · " + t.cols[y]
	}
	return name
}

func (t *table) times(local bool) bool {
	for i := range t.rows {
		r, ok := &t.rows[i], false
		if r.at, ok = parseTime(r.cells[t.x], local); !ok {
			return false
		}
	}
	sort.SliceStable(t.rows, func(a, b int) bool { return t.rows[a].at < t.rows[b].at })
	return true
}

var timeLayouts = [...]string{
	"2006-01-02", time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05", "2006-01-02T15:04",
	"2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01", "2006",
	"2006/01/02", "2 Jan 2006", "Jan 2 2006", "Jan 2, 2006", "Jan 2006", "15:04:05", "15:04",
}

func parseTime(s string, local bool) (int64, bool) {
	t, zoned := time.Time{}, true
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && len(s) != 4 {
		if len(s) == 10 {
			n *= 1000
		} else if len(s) != 13 {
			return 0, false
		}
		t = time.UnixMilli(n)
	} else {
		for i := 0; ; i++ {
			if i == len(timeLayouts) {
				return 0, false
			}
			if t, err = time.Parse(timeLayouts[i], s); err == nil {
				zoned = strings.HasSuffix(timeLayouts[i], "Z07:00")
				break
			}
		}
	}
	ms := t.UnixMilli()
	if local && zoned {
		_, off := t.In(time.Local).Zone()
		ms += int64(off) * 1000
	}
	return ms, true
}

func timeLabels(at []int64) []string {
	const day = 24 * 3600 * 1000
	first, last := at[0], at[len(at)-1]
	layout, days := "Jan 2 15:04", true
	for _, ms := range at {
		days = days && ms%day == 0
	}
	switch {
	case days && last-first > 364*day:
		layout = "2006-01-02"
	case days:
		layout = "Jan 2"
	case last-first < 60*1000:
		layout = "15:04:05"
	case last-first < day:
		layout = "15:04"
	}
	out := make([]string, len(at))
	for i, ms := range at {
		out[i] = time.UnixMilli(ms).UTC().Format(layout)
	}
	return out
}
