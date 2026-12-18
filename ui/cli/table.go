package cli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/term"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
)

const maxTableBytes = 32 << 20

func runTable(args []string, sio IO) int {
	fs := newFlags("table", "table [FLAGS] < DATA",
		"Show a table from standard input and print the row the person chooses, as CSV.\n"+
			"The data is CSV, TSV, or JSON: a list of objects or a list of lists.\n"+
			"Click a column head or press s to sort. With --print, or with no terminal,\n"+
			"print the table and stop.", sio)
	print := fs.Bool("print", false, "print the table and stop")
	cols := fs.String("columns", "", "column titles, separated by commas, for data with no head row")
	rows := fs.Int("height", 12, "the most rows the table shows")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	data, err := io.ReadAll(io.LimitReader(sio.In, maxTableBytes+1))
	if err == nil && len(data) > maxTableBytes {
		err = fmt.Errorf("the data is larger than %d MB", maxTableBytes>>20)
	}
	var head []string
	var body [][]string
	if err == nil {
		head, body, err = readTable(data, *cols)
	}
	if err != nil {
		fmt.Fprintf(sio.Err, "kit table: %v\n", err)
		return Usage
	}
	t := &kit.Table[[]string]{ID: hit.Key("kit.table"), Focused: true}
	for j, title := range head {
		t.Columns = append(t.Columns, kit.Column[[]string]{
			Title:   title,
			Text:    func(r []string) string { return field(r, j) },
			Compare: func(a, b []string) int { return compareCells(field(a, j), field(b, j)) },
		})
	}
	t.Row = func(i int) []string { return body[i] }
	t.Len = func() int { return len(body) }
	h := min(len(body), max(*rows, 1)) + 1
	if *print || !term.IsTerminal(sio.Err) && !term.IsTerminal(sio.Out) {
		t.Cursor, t.Focused = -1, false
		return printFrame(sio, *fs.accent, h, func(f *ui.Frame) { t.Draw(f, f.Rect()) })
	}
	host, code, ok := fs.open(h + 1)
	if !ok {
		return code
	}
	chosen := -1
	_ = host.Run(func(f *ui.Frame) {
		f.FillSlot(f.Rect(), ui.Surface, 0)
		t.Draw(f, cell.Rect{W: f.Buf.W, H: f.Buf.H - 1})
		kit.Hints(f, cell.Rect{X: 1, Y: f.Buf.H - 1, W: f.Buf.W - 2, H: 1}, []kit.Hint{
			{Key: "↑↓", Label: "move", Priority: 2}, {Key: "←→", Label: "column", Priority: 0},
			{Key: "s", Label: "sort", Priority: 1}, {Key: "↵", Label: "choose", Priority: 3},
			{Key: "esc", Label: "cancel", Priority: 3},
		}, 2)
	}, func(ev ui.Event) bool {
		if ev.Is("esc", "ctrl+c", "q") {
			return true
		}
		a := t.Update(ev)
		if a.Kind == ui.Activate && (ev.Kind == ui.KeyEvent || ev.Mouse.Count >= 2) {
			chosen = a.Index
			return true
		}
		return false
	})
	host.Close()
	if chosen < 0 {
		return Cancel
	}
	w := csv.NewWriter(sio.Out)
	_ = w.Write(body[chosen])
	w.Flush()
	return OK
}

// printFrame draws an h row frame at the width of standard output and
// prints it there.
func printFrame(sio IO, accent string, h int, draw func(f *ui.Frame)) int {
	f := ui.NewFrame(term.Width(sio.Out, 100), h, themer(accent)(nil))
	f.Begin(time.Now())
	f.FillSlot(f.Rect(), ui.Surface, 0)
	draw(f)
	f.End()
	if err := term.Print(sio.Out, f); err != nil {
		return No
	}
	return OK
}

func field(r []string, j int) string {
	if j < len(r) {
		return r[j]
	}
	return ""
}

// compareCells orders numbers by value and the rest as text.
func compareCells(a, b string) int {
	fa, ea := strconv.ParseFloat(strings.TrimSpace(a), 64)
	fb, eb := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if ea == nil && eb == nil {
		switch {
		case fa < fb:
			return -1
		case fa > fb:
			return 1
		}
		return 0
	}
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

// readTable reads CSV, TSV or JSON. cols, when set, names the columns and
// every row is data.
func readTable(data []byte, cols string) (head []string, body [][]string, err error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 {
		return nil, nil, fmt.Errorf("there is no data on standard input")
	}
	switch {
	case trim[0] == '[':
		head, body, err = readJSON(trim)
	default:
		r := csv.NewReader(bytes.NewReader(data))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		if first, _, _ := bytes.Cut(data, []byte("\n")); bytes.Count(first, []byte("\t")) > 0 {
			r.Comma = '\t'
		}
		body, err = r.ReadAll()
		if err == nil && cols == "" && len(body) > 0 {
			head, body = body[0], body[1:]
		}
	}
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the data: %w", err)
	}
	if cols != "" {
		head = strings.Split(cols, ",")
	}
	n := len(head)
	for _, r := range body {
		n = max(n, len(r))
	}
	for len(head) < n {
		head = append(head, "")
	}
	return head, body, nil
}

func readJSON(data []byte) ([]string, [][]string, error) {
	var rows []any
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, nil, err
	}
	var head []string
	seen := map[string]bool{}
	for _, r := range rows {
		if o, ok := r.(map[string]any); ok {
			keys := make([]string, 0, len(o))
			for k := range o {
				if !seen[k] {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				seen[k] = true
				head = append(head, k)
			}
		}
	}
	body := make([][]string, 0, len(rows))
	for _, r := range rows {
		switch v := r.(type) {
		case map[string]any:
			row := make([]string, len(head))
			for j, k := range head {
				row[j] = jsonText(v[k])
			}
			body = append(body, row)
		case []any:
			row := make([]string, len(v))
			for j, c := range v {
				row[j] = jsonText(c)
			}
			body = append(body, row)
		default:
			body = append(body, []string{jsonText(v)})
		}
	}
	return head, body, nil
}

func jsonText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
