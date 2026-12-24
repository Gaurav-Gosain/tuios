package page

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

type lines string

func (l *lines) UnmarshalJSON(b []byte) error {
	var many []string
	if json.Unmarshal(b, &many) == nil {
		*l = lines(strings.Join(many, ""))
		return nil
	}
	return json.Unmarshal(b, (*string)(l))
}

// Notebook reads a Jupyter notebook: its words, its code and what the code
// printed and drew.
func Notebook(src []byte) (*Doc, error) {
	type output struct {
		Kind  string                     `json:"output_type"`
		Text  lines                      `json:"text"`
		Data  map[string]json.RawMessage `json:"data"`
		Trace []string                   `json:"traceback"`
	}
	type part struct {
		Kind    string                      `json:"cell_type"`
		Source  lines                       `json:"source"`
		Input   lines                       `json:"input"`
		Outputs []output                    `json:"outputs"`
		Files   map[string]map[string]lines `json:"attachments"`
	}
	var book struct {
		Cells  []part `json:"cells"`
		Sheets []struct {
			Cells []part `json:"cells"`
		} `json:"worksheets"`
		Meta struct {
			Language struct {
				Name string `json:"name"`
			} `json:"language_info"`
			Kernel struct {
				Language string `json:"language"`
			} `json:"kernelspec"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(src, &book); err != nil {
		return nil, err
	}
	for _, sheet := range book.Sheets {
		book.Cells = append(book.Cells, sheet.Cells...)
	}
	if book.Cells == nil {
		return nil, errors.New("not a notebook")
	}
	lang := book.Meta.Language.Name
	if lang == "" {
		lang = book.Meta.Kernel.Language
	}
	if lang == "" {
		lang = "python"
	}
	out := &Doc{anchors: map[string]int{}}
	add := func(d *Doc) {
		at := len(out.parts)
		out.parts = append(out.parts, d.parts...)
		for id, k := range d.anchors {
			if _, ok := out.anchors[id]; !ok {
				out.anchors[id] = at + k
			}
		}
	}
	for _, c := range book.Cells {
		text := string(c.Source)
		if text == "" {
			text = string(c.Input)
		}
		if c.Kind == "markdown" {
			for name, kinds := range c.Files {
				for mime, data := range kinds {
					text = strings.ReplaceAll(text, "attachment:"+name, "data:"+mime+";base64,"+strings.Join(strings.Fields(string(data)), ""))
				}
			}
			add(Markdown(text))
			continue
		}
		if strings.TrimSpace(text) != "" {
			as := lang
			if c.Kind == "raw" {
				as = ""
			}
			out.parts = append(out.parts, block{kind: code, lang: as, text: strings.TrimSuffix(text, "\n")})
		}
		for _, o := range c.Outputs {
			switch {
			case o.Data != nil:
				add(drawn(o.Data))
			case o.Trace != nil:
				out.parts = append(out.parts, block{kind: math, text: plainText(strings.Join(o.Trace, "\n"))})
			case o.Text != "":
				out.parts = append(out.parts, block{kind: math, text: plainText(strings.TrimSuffix(string(o.Text), "\n"))})
			}
		}
	}
	return out, nil
}

func drawn(data map[string]json.RawMessage) *Doc {
	text := func(mime string) string {
		var l lines
		if json.Unmarshal(data[mime], &l) != nil {
			return ""
		}
		return string(l)
	}
	for _, mime := range []string{"image/png", "image/jpeg", "image/gif", "image/webp"} {
		if b := text(mime); b != "" {
			return onePicture("data:" + mime + ";base64," + b)
		}
	}
	if b := text("image/svg+xml"); b != "" {
		return onePicture("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(b)))
	}
	if b := text("text/html"); b != "" {
		if d := HTML(b); !d.Empty() {
			return d
		}
	}
	if b := text("text/markdown"); b != "" {
		return Markdown(b)
	}
	if b := text("text/plain"); b != "" {
		return &Doc{parts: []block{{kind: math, text: plainText(b)}}}
	}
	return &Doc{}
}

func onePicture(src string) *Doc {
	return &Doc{parts: []block{{kind: paragraph, runs: []run{{pic: &picture{from: []source{{src: src}}}}}}}}
}

func plainText(t string) string {
	var w strings.Builder
	for i := 0; i < len(t); i++ {
		if t[i] != 0x1b {
			w.WriteByte(t[i])
			continue
		}
		if i+1 < len(t) && t[i+1] == '[' {
			for i += 2; i < len(t) && (t[i] < 0x40 || t[i] > 0x7e); i++ {
			}
		}
	}
	return w.String()
}

// Pictures returns the addresses of the pictures of the document, each once.
func (d *Doc) Pictures() []string {
	var out []string
	var see func(list []block)
	see = func(list []block) {
		for _, b := range list {
			for _, r := range b.runs {
				if r.pic == nil {
					continue
				}
				for _, f := range r.pic.from {
					if !slices.Contains(out, f.src) {
						out = append(out, f.src)
					}
				}
			}
			see(b.head)
			see(b.kids)
			for _, row := range b.cells {
				for _, c := range row {
					see(c.kids)
				}
			}
		}
	}
	see(d.parts)
	return out
}
