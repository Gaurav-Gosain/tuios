package dockengine

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// Row is one row of a JSON row set, as the rail's custom section draws it.
// Every field is laundered: no escape sequence and no control character
// reaches the screen from it.
type Row struct {
	Title  string
	Detail string
	Glyph  string
	// Color is one of RowColors, or empty for the default ink.
	Color  string
	Action Action
}

// Action is what a click on a row, or enter on it, does. Kind is empty for a
// row that does nothing.
type Action struct {
	Kind   string
	Target string
}

// The action kinds of a row.
const (
	ActionFocus = "focus"
	ActionRun   = "run"
	ActionURL   = "url"
)

// RowColors are the colour tokens a row can name. They are theme roles, not
// colours, so a row set reads well in every theme.
var RowColors = []string{"accent", "info", "success", "warning", "error", "muted", "dim"}

const (
	rowTextMax   = 200
	rowGlyphMax  = 2
	rowTargetMax = 4096
)

type rawRow struct {
	Title  string          `json:"title"`
	Detail string          `json:"detail"`
	Glyph  string          `json:"glyph"`
	Color  string          `json:"color"`
	Colour string          `json:"colour"`
	Action json.RawMessage `json:"action"`
}

type rawAction struct {
	Focus string `json:"focus"`
	Run   string `json:"run"`
	URL   string `json:"url"`
}

// ParseRows reads one row set: a JSON list of rows, or an object with a rows
// list. It keeps the first maxRows rows and drops a row with no title, detail
// or glyph. An empty input is an empty set.
func ParseRows(data []byte, maxRows int) ([]Row, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, nil
	}
	var raw []rawRow
	switch data[0] {
	case '[':
		if err := jsonx.Unmarshal(data, &raw); err != nil {
			return nil, rowSetError(err)
		}
	case '{':
		var wrap struct {
			Rows []rawRow `json:"rows"`
		}
		if err := jsonx.Unmarshal(data, &wrap); err != nil {
			return nil, rowSetError(err)
		}
		raw = wrap.Rows
	default:
		return nil, errfmt.Errorf("bad JSON: the output is not a list or an object with rows")
	}
	rows := make([]Row, 0, min(len(raw), max(maxRows, 0)))
	for _, r := range raw {
		if len(rows) >= maxRows {
			break
		}
		row := Row{
			Title:  rowText(r.Title, rowTextMax),
			Detail: rowText(r.Detail, rowTextMax),
			Glyph:  rowText(r.Glyph, rowGlyphMax),
			Color:  rowColor(r.Color, r.Colour),
			Action: rowAction(r.Action),
		}
		if row.Title == "" && row.Detail == "" && row.Glyph == "" {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func rowSetError(err error) error {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && strings.HasPrefix(msg, "json") {
		msg = msg[i+2:]
	}
	return errfmt.Errorf("bad JSON: %s", overlay.Truncate(msg, 80))
}

func rowText(s string, width int) string {
	s = strings.TrimSpace(ansi.Strip(Sanitize(s)))
	return overlay.Truncate(s, width)
}

func rowColor(names ...string) string {
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		for _, c := range RowColors {
			if n == c {
				return c
			}
		}
	}
	return ""
}

func rowAction(data json.RawMessage) Action {
	if len(bytes.TrimSpace(data)) == 0 {
		return Action{}
	}
	var a rawAction
	if jsonx.Unmarshal(data, &a) != nil {
		return Action{}
	}
	clean := func(s string) string {
		s = strings.TrimSpace(ansi.Strip(Sanitize(s)))
		if len(s) > rowTargetMax {
			return ""
		}
		return s
	}
	switch {
	case clean(a.Focus) != "":
		return Action{Kind: ActionFocus, Target: clean(a.Focus)}
	case clean(a.Run) != "":
		return Action{Kind: ActionRun, Target: clean(a.Run)}
	case clean(a.URL) != "":
		return Action{Kind: ActionURL, Target: clean(a.URL)}
	}
	return Action{}
}

// RowsText is a row set as plain lines, a title and its detail on each, for
// a reader that draws text rows only, such as list-dock-components.
func RowsText(rows []Row) string {
	var b strings.Builder
	for i, r := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		parts := make([]string, 0, 3)
		for _, p := range []string{r.Glyph, r.Title, r.Detail} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		b.WriteString(strings.Join(parts, " "))
	}
	return b.String()
}
