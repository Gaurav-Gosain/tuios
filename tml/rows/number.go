package rows

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Issue identifies a cell that cannot supply a height. Row starts at zero.
type Issue struct {
	Row                 int
	Name, Value, Reason string
}

// Result keeps the rows that need attention alongside the answer.
// OK is false when there is no answer, including an invalid last row for last.
type Result struct {
	Value  float64
	OK     bool
	Issues []Issue
}

// Calculate accepts sum, max, last or count. Count includes every row.
// x names a label field and y names the value. A scalar row is its own value.
func Calculate(data []any, x, y, op string) Result {
	var result Result
	for i, item := range data {
		name := ""
		v := item
		if m, ok := item.(map[string]any); ok {
			if label := m[x]; x != "" && label != nil {
				name = fmt.Sprint(label)
			}
			v = m[y]
		}
		f, ok := v.(float64)
		if s, isText := v.(string); isText {
			f, ok = Number(s)
		}
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			if strings.TrimSpace(name) == "" {
				name = "Row " + strconv.Itoa(i+1)
			}
			issue := Issue{Row: i, Name: name, Reason: "Enter a number."}
			if v != nil {
				issue.Value = fmt.Sprint(v)
			}
			if strings.TrimSpace(issue.Value) == "" {
				issue.Reason = "The cell is empty. Enter a number."
			} else {
				issue.Reason = "This value is not a number. Enter a number."
			}
			result.Issues = append(result.Issues, issue)
			continue
		}
		switch op {
		case "sum":
			result.Value += f
			result.OK = true
		case "max":
			if !result.OK || f > result.Value {
				result.Value = f
			}
			result.OK = true
		case "last":
			if i == len(data)-1 {
				result.Value, result.OK = f, true
			}
		}
	}
	if op == "count" {
		result.Value, result.OK = float64(len(data)), true
	}
	if math.IsInf(result.Value, 0) {
		result.Value, result.OK = 0, false
	}
	return result
}

// Source holds the most recent successful read and the latest error.
type Source struct {
	Data        []any
	Time, Error string
}

// Update replaces the snapshot only when the read succeeds.
func (s *Source) Update(data []any, err error, now time.Time) {
	if err != nil {
		s.Error = err.Error()
		return
	}
	s.Data, s.Time, s.Error = data, now.Format("15:04"), ""
}

// Mark sets or clears a sample mark on an object row, or all rows for -1.
func Mark(data []any, i int, sample bool) {
	if i == -1 {
		for j := range data {
			Mark(data, j, sample)
		}
		return
	}
	if i < 0 || i >= len(data) {
		return
	}
	if row, ok := data[i].(map[string]any); ok && row != nil {
		if sample {
			row["_sample"] = true
		} else {
			delete(row, "_sample")
		}
	}
}

// Samples counts marked object rows.
func Samples(data []any) int {
	count := 0
	for _, item := range data {
		if row, ok := item.(map[string]any); ok && row["_sample"] == true {
			count++
		}
	}
	return count
}
