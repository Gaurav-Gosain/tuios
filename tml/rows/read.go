// Package rows reads pasted tables and files for TML charts.
package rows

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits apply before a table is returned. No result is truncated.
const (
	MaxBytes   = 1 << 20
	MaxRows    = 10000
	MaxColumns = 128
	MaxCells   = 100000
)

// Table keeps original cell text. X and Y are the suggested column indices,
// or -1. Names and Heights include the suggestions.
type Table struct {
	Header         bool
	HeaderRow      []string // original first record when Header is true
	Issues         []Issue  // invalid heights for the suggested Y
	Columns        []Column
	Rows           [][]string
	X, Y           int
	Names, Heights []int
}

// Column has a display name, a unique TML field and an inferred type.
type Column struct{ Name, Key, Kind string }

// Read reads a bounded UTF-8 file or stream.
func Read(r io.Reader) (*Table, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	return Parse(string(b))
}

// Parse chooses the delimiter and guesses whether the first record is a header.
// It also reads the first sheet of an Excel file. A blank row in a table with
// more than one column is not data.
func Parse(text string) (*Table, error) { return parse(text, nil) }

// ParseHeader sets the header choice explicitly.
func ParseHeader(text string, hasHeader bool) (*Table, error) { return parse(text, &hasHeader) }

func parse(text string, header *bool) (*Table, error) {
	if len(text) > MaxBytes {
		return nil, fmt.Errorf("the table is larger than %d MB. Use a smaller table", MaxBytes>>20)
	}
	if isExcel(text) {
		records, err := excel(text)
		if err != nil {
			return nil, err
		}
		cols := 0
		for _, r := range records {
			cols = max(cols, len(r))
		}
		return table(records, cols, header)
	}
	text = strings.TrimPrefix(text, "\ufeff")
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, errors.New("the table contains letters that do not open. In your spreadsheet, save it as an Excel file")
	}
	if !strings.Contains(text, "\n") {
		text = strings.ReplaceAll(text, "\r", "\n")
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delimiter(text)
	if err := checkWidth(text, r.Comma); err != nil {
		return nil, err
	}
	r.FieldsPerRecord = -1
	var records [][]string
	cols := 0
	add := func(rec []string) error {
		cols = max(cols, len(rec))
		if cols > MaxColumns {
			return fmt.Errorf("the table exceeds %d columns. Use fewer columns", MaxColumns)
		}
		if len(records) > MaxRows {
			return fmt.Errorf("the table exceeds %d rows. Use fewer rows", MaxRows)
		}
		if len(records)*cols > MaxCells {
			return fmt.Errorf("the table exceeds %d cells. Use fewer rows or columns", MaxCells)
		}
		records = append(records, rec)
		return nil
	}
	for {
		rest := text[r.InputOffset():]
		for strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\r\n") {
			if err := add([]string{""}); err != nil {
				return nil, err
			}
			rest = strings.TrimPrefix(strings.TrimPrefix(rest, "\r"), "\n")
		}
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("cannot read the table. Check the quotes. %w", err)
		}
		if err := add(rec); err != nil {
			return nil, err
		}
	}
	return table(records, cols, header)
}

func table(records [][]string, cols int, header *bool) (*Table, error) {
	records = tidy(records, cols)
	t := &Table{Rows: records, X: -1, Y: -1}
	if header != nil {
		t.Header = *header
	} else {
		t.Header = guessHeader(records)
	}
	if t.Header && len(records) > 0 {
		t.HeaderRow = records[0]
		t.Rows = records[1:]
	}
	if len(t.Rows) == 0 {
		return nil, errors.New("the table has no data rows. Add a row")
	}
	if len(t.Rows) > MaxRows {
		return nil, fmt.Errorf("the table exceeds %d rows. Use fewer rows", MaxRows)
	}
	if len(t.Rows)*cols > MaxCells {
		return nil, fmt.Errorf("the table exceeds %d cells. Use fewer rows or columns", MaxCells)
	}
	for i, row := range t.Rows {
		if len(row) < cols {
			t.Rows[i] = append(row, make([]string, cols-len(row))...)
		}
	}
	used := map[string]bool{"role": true, "series": true, "_sample": true}
	for j := range cols {
		name := ""
		if t.Header && j < len(records[0]) {
			name = strings.TrimSpace(records[0][j])
		}
		if name == "" {
			name = "Column " + strconv.Itoa(j+1)
		}
		key := field(name, j)
		base := key
		for k := 2; used[key]; k++ {
			key = base + "_" + strconv.Itoa(k)
		}
		used[key] = true
		t.Columns = append(t.Columns, Column{Name: name, Key: key})
	}
	t.infer()
	if t.Y >= 0 {
		for i, row := range t.Rows {
			if _, ok := Number(row[t.Y]); !ok {
				name := ""
				if t.X >= 0 {
					name = row[t.X]
				}
				t.Issues = append(t.Issues, invalid(i, name, row[t.Y]))
			}
		}
	}
	return t, nil
}

func tidy(records [][]string, cols int) [][]string {
	blank := func(r []string) bool {
		for _, s := range r {
			if strings.TrimSpace(s) != "" {
				return false
			}
		}
		return true
	}
	if cols > 1 {
		return slices.DeleteFunc(records, blank)
	}
	for len(records) > 0 && blank(records[len(records)-1]) {
		records = records[:len(records)-1]
	}
	return records
}

func field(name string, j int) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r >= '0' && r <= '9' && b.Len() > 0 {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			b.WriteByte('_')
		}
		if b.Len() == 48 {
			break
		}
	}
	if b.Len() == 0 {
		return "column" + strconv.Itoa(j+1)
	}
	return b.String()
}

func delimiter(text string) rune {
	quoted, comma, semi := false, false, false
	for _, c := range text {
		if c == '"' {
			quoted = !quoted
		}
		if quoted {
			continue
		}
		switch c {
		case '\t':
			return '\t'
		case ';':
			semi = true
		case ',':
			comma = true
		case '\n':
			if semi {
				return ';'
			}
			if comma {
				return ','
			}
		}
	}
	if semi {
		return ';'
	}
	return ','
}

func checkWidth(text string, sep rune) error {
	quoted := false
	cols := 1
	for _, c := range text {
		switch {
		case c == '"':
			quoted = !quoted
		case quoted:
			continue
		case c == '\n':
			cols = 1
		case c == sep:
			cols++
			if cols > MaxColumns {
				return fmt.Errorf("the table exceeds %d columns. Use fewer columns", MaxColumns)
			}
		}
	}
	return nil
}

func guessHeader(records [][]string) bool {
	if len(records) < 2 {
		return false
	}
	known, transition := false, false
	for j, v := range records[0] {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if kind(v) != "text" {
			return false
		}
		switch strings.ToLower(v) {
		case "closed", "unknown", "n/a", "na", "null", "-", "?":
			return false
		case "name", "label", "time", "date", "day", "hour", "value", "amount", "count", "cups", "money", "price", "total", "sales", "quantity", "qty", "id":
			known = true
		}
		for _, row := range records[1:min(12, len(records))] {
			if j < len(row) && strings.TrimSpace(row[j]) != "" && kind(row[j]) != "text" {
				transition = true
				break
			}
		}
	}
	return known || transition && len(records[0]) > 1
}

// Number parses a finite decimal, optionally with currency and digit groups.
func Number(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	sign := ""
	if len(s) > 0 && (s[0] == '-' || s[0] == '+') {
		sign, s = s[:1], s[1:]
	}
	if r, n := utf8.DecodeRuneInString(s); currency(r) {
		s = strings.TrimSpace(s[n:])
		if sign == "" && len(s) > 0 && (s[0] == '-' || s[0] == '+') {
			sign, s = s[:1], s[1:]
		}
	}
	if s == "" || s[0] == '+' || s[0] == '-' || strings.ContainsAny(s, "_xX") {
		return 0, false
	}
	if strings.Contains(s, ",") {
		whole, _, _ := strings.Cut(s, ".")
		if strings.Count(whole, ",") != strings.Count(s, ",") {
			return 0, false
		}
		first := true
		for group := range strings.SplitSeq(whole, ",") {
			if len(group) == 0 || len(group) > 3 || !first && len(group) != 3 {
				return 0, false
			}
			for _, r := range group {
				if r < '0' || r > '9' {
					return 0, false
				}
			}
			first = false
		}
		s = strings.ReplaceAll(s, ",", "")
	}
	v, err := strconv.ParseFloat(sign+s, 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	return v, true
}

// Exact is Number for a cell that keeps its digits. It refuses a whole number
// that a float64 cannot hold, such as a long account number.
func Exact(s string) (float64, bool) {
	v, ok := Number(s)
	if !ok || math.Abs(v) < 1<<53 {
		return v, ok
	}
	mantissa, exponent := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mantissa = s[:i]
		exponent, _ = strconv.Atoi(strings.TrimSpace(s[i+1:]))
	}
	mantissa = strings.TrimSpace(mantissa)
	if i := strings.IndexByte(mantissa, '.'); i >= 0 {
		exponent -= len(mantissa) - i - 1
	}
	digits := strings.TrimLeft(strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, mantissa), "0")
	whole := strconv.FormatFloat(math.Abs(v), 'f', 0, 64)
	if len(digits)+exponent != len(whole) || strings.TrimRight(digits, "0") != strings.TrimRight(whole, "0") {
		return v, false
	}
	return v, whole == strconv.FormatFloat(math.Abs(v), 'f', -1, 64)
}

func currency(r rune) bool { return r == '$' || r == '£' || r == '€' || r == '¥' || r == '₹' }

func kind(s string) string {
	s = strings.TrimSpace(s)
	if _, ok := Number(s); ok {
		if strings.ContainsFunc(s, currency) {
			return "money"
		}
		return "number"
	}
	if len(s) > 0 && len(s) <= 32 && s[0] >= '0' && s[0] <= '9' {
		for _, layout := range []string{"3 pm", "3pm", "3:04 pm", "15:04", "15:04:05"} {
			if _, err := time.Parse(layout, strings.ToLower(s)); err == nil {
				return "time"
			}
		}
		for _, layout := range []string{"2 Jan", "2 Jan 2006", "2006-01-02", "1/2/2006", "2/1/2006"} {
			if _, err := time.Parse(layout, s); err == nil {
				return "date"
			}
		}
	}
	return "text"
}

func (t *Table) infer() {
	nameScores := make([]int, len(t.Columns))
	bestHeight := -100
	for j := range t.Columns {
		c := &t.Columns[j]
		seen := map[string]bool{}
		nums, money, filled := 0, 0, 0
		for _, row := range t.Rows {
			s := strings.TrimSpace(row[j])
			if s == "" {
				continue
			}
			seen[s] = true
			filled++
			k := kind(s)
			if k == "money" {
				money++
			}
			if k == "number" || k == "money" {
				nums++
			}
			if c.Kind == "" {
				c.Kind = k
			} else if c.Kind != k {
				c.Kind = "mixed"
			}
		}
		if len(seen) == 0 {
			c.Kind = "text"
			continue
		}
		if nums > 0 {
			t.Heights = append(t.Heights, j)
			score := 100 * nums / filled
			if money > 0 {
				if nums == filled {
					c.Kind = "money"
				}
				score -= 30
			}
			if score > bestHeight {
				bestHeight, t.Y = score, j
			}
		}
		if nums == 0 || c.Kind == "mixed" && 2*nums < filled {
			nameScores[j] = len(seen)
			t.Names = append(t.Names, j)
		}
	}
	for _, j := range t.Names {
		if j != t.Y && (t.X < 0 || nameScores[j] > nameScores[t.X]) {
			t.X = j
		}
	}
	if len(t.Names) == 0 && len(t.Heights) > 1 {
		t.Names = append(t.Names, t.Heights...)
		t.X, t.Y = t.Names[0], t.Heights[1]
	}
}

// Data converts numeric cells to float64. Invalid cells keep their text.
func (t *Table) Data() []any {
	data := make([]any, len(t.Rows))
	for i, row := range t.Rows {
		m := make(map[string]any, len(t.Columns))
		for j, c := range t.Columns {
			if j >= len(row) {
				break
			}
			if f, ok := Exact(row[j]); ok {
				m[c.Key] = f
			} else {
				m[c.Key] = row[j]
			}
		}
		data[i] = m
	}
	return data
}
