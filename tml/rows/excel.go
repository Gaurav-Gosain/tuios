package rows

import (
	"archive/zip"
	"errors"
	"fmt"
	"html"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
)

var errExcel = errors.New("the Excel file cannot be read. Save it again, or save it as CSV")

const excelPart = 16 << 20

func isExcel(text string) bool { return strings.HasPrefix(text, "PK\x03\x04") }

func excel(text string) ([][]string, error) {
	z, err := zip.NewReader(strings.NewReader(text), int64(len(text)))
	if err != nil {
		return nil, errExcel
	}
	read := func(name string) string {
		for _, f := range z.File {
			if f.Name != name {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return ""
			}
			defer func() { _ = r.Close() }()
			b, err := io.ReadAll(io.LimitReader(r, excelPart+1))
			if err != nil || len(b) > excelPart {
				return ""
			}
			return string(b)
		}
		return ""
	}
	sheet := read(firstSheet(read))
	if sheet == "" {
		return nil, errExcel
	}
	var words []string
	item := ""
	tags(read("xl/sharedStrings.xml"), func(name, _, body string) {
		switch name {
		case "si":
			item = ""
		case "t":
			item += body
		case "/si":
			words = append(words, item)
		}
	})
	kinds := styles(read("xl/styles.xml"))
	early := strings.Contains(read("xl/workbook.xml"), "date1904=\"1\"")
	var out [][]string
	var bad error
	var row []string
	kind, style, col, value := "", 0, 0, ""
	cells := 0
	done := func() {
		if col >= MaxColumns {
			bad = fmt.Errorf("the table exceeds %d columns. Use fewer columns", MaxColumns)
			return
		}
		if cells++; cells > MaxCells {
			bad = fmt.Errorf("the table exceeds %d cells. Use fewer rows or columns", MaxCells)
			return
		}
		for len(row) <= col {
			row = append(row, "")
		}
		switch kind {
		case "s":
			i, err := strconv.Atoi(value)
			if err != nil || i < 0 || i >= len(words) {
				bad = errExcel
				return
			}
			value = words[i]
		case "b":
			value = map[string]string{"1": "yes", "0": "no"}[value]
		case "", "n":
			if style < len(kinds) && kinds[style] != "" {
				value = excelTime(value, kinds[style], early)
			} else if f, err := strconv.ParseFloat(value, 64); err == nil {
				value = strconv.FormatFloat(f, 'f', -1, 64)
			}
		}
		row[col] = value
	}
	open := false
	next := 0
	tags(sheet, func(name, attrs, body string) {
		if bad != nil {
			return
		}
		switch name {
		case "row":
			if n, err := strconv.Atoi(attr(attrs, "r")); err == nil && n > len(out)+1 && n <= MaxRows+1 && len(out) > 0 {
				out = append(out, make([][]string, n-len(out)-1)...)
			}
			row, next = nil, 0
		case "c":
			kind, value, open = attr(attrs, "t"), "", true
			style, _ = strconv.Atoi(attr(attrs, "s"))
			col = next
			if at := attr(attrs, "r"); at != "" {
				col = column(at)
			}
			next = col + 1
		case "v", "t":
			if open {
				value += body
			}
		case "/c":
			done()
			open = false
		case "/row":
			if out = append(out, row); len(out) > MaxRows+1 {
				bad = fmt.Errorf("the table exceeds %d rows. Use fewer rows", MaxRows)
			}
		}
	})
	for i := range out {
		if len(out[i]) == 0 {
			out[i] = []string{""}
		}
	}
	return out, bad
}

func firstSheet(read func(string) string) string {
	id := ""
	tags(read("xl/workbook.xml"), func(name, attrs, _ string) {
		if state := attr(attrs, "state"); name == "sheet" && id == "" && (state == "" || state == "visible") {
			id = attr(attrs, "r:id")
		}
	})
	file := "xl/worksheets/sheet1.xml"
	tags(read("xl/_rels/workbook.xml.rels"), func(name, attrs, _ string) {
		if name == "Relationship" && attr(attrs, "Id") == id && id != "" {
			to := attr(attrs, "Target")
			if strings.HasPrefix(to, "/") {
				file = strings.TrimPrefix(to, "/")
			} else {
				file = path.Join("xl", to)
			}
		}
	})
	return file
}

func tags(s string, fn func(name, attrs, body string)) {
	for {
		_, after, ok := strings.Cut(s, "<")
		if !ok {
			return
		}
		in, tail, ok := strings.Cut(after, ">")
		if !ok {
			return
		}
		s = tail
		if in == "" || in[0] == '?' || in[0] == '!' {
			continue
		}
		in, empty := strings.CutSuffix(in, "/")
		name, attrs, _ := strings.Cut(strings.TrimSpace(in), " ")
		slash := ""
		if strings.HasPrefix(name, "/") {
			slash, name = "/", name[1:]
		}
		if _, local, ok := strings.Cut(name, ":"); ok {
			name = local
		}
		body, _, _ := strings.Cut(tail, "<")
		if empty {
			body = ""
		}
		fn(slash+name, attrs, html.UnescapeString(body))
		if empty {
			fn("/"+name, "", "")
		}
	}
}

func attr(attrs, name string) string {
	for {
		i := strings.Index(attrs, name+"=\"")
		if i < 0 {
			return ""
		}
		v := attrs[i+len(name)+2:]
		if i == 0 || attrs[i-1] == ' ' || attrs[i-1] == '\n' || attrs[i-1] == '\t' {
			v, _, _ = strings.Cut(v, "\"")
			return html.UnescapeString(v)
		}
		attrs = v
	}
}

func column(at string) int {
	n := 0
	for _, r := range at {
		if r < 'A' || r > 'Z' || n > MaxColumns {
			break
		}
		n = n*26 + int(r-'A') + 1
	}
	return max(n-1, 0)
}

func styles(s string) []string {
	custom := map[string]string{}
	var out []string
	in := false
	tags(s, func(name, attrs, _ string) {
		switch name {
		case "numFmt":
			custom[attr(attrs, "numFmtId")] = timeKind(attr(attrs, "formatCode"))
		case "cellXfs":
			in = true
		case "/cellXfs":
			in = false
		case "xf":
			if !in {
				return
			}
			id := attr(attrs, "numFmtId")
			k := custom[id]
			switch n, _ := strconv.Atoi(id); {
			case n >= 14 && n <= 17:
				k = "date"
			case n >= 18 && n <= 21, n >= 45 && n <= 47:
				k = "time"
			case n == 22:
				k = "date time"
			}
			out = append(out, k)
		}
	})
	return out
}

func timeKind(code string) string {
	var b strings.Builder
	skip := rune(0)
	for _, r := range code {
		switch {
		case skip == '\\':
			skip = 0
		case skip != 0:
			if r == skip {
				skip = 0
			}
		case r == '"' || r == '\\':
			skip = r
		case r == '[':
			skip = ']'
		default:
			b.WriteRune(r)
		}
	}
	c := strings.ToLower(b.String())
	date, clock := strings.ContainsAny(c, "yd"), strings.ContainsAny(c, "hs")
	switch {
	case date && clock:
		return "date time"
	case date:
		return "date"
	case clock:
		return "time"
	}
	return ""
}

func excelTime(v, kind string, early bool) string {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || f > 2958466 {
		return v
	}
	zero := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if early {
		zero = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	t := zero.AddDate(0, 0, int(f)).Add(time.Duration((f - float64(int(f))) * 86400 * float64(time.Second))).Round(time.Second)
	switch kind {
	case "time":
		return t.Format("15:04")
	case "date time":
		return t.Format("2 Jan 15:04")
	}
	return t.Format("2 Jan 2006")
}
