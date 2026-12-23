package editor

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/tml/rows"
)

var statePath = regexp.MustCompile(`^state\.([A-Za-z_]\w*)$`)

func stateKey(v string) string {
	if m := statePath.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	return ""
}

func stateOf(root *tml.Node) record {
	if list, ok := records([]byte("[" + root.AttrString("state") + "]")); ok && len(list) == 1 && list[0].vals != nil {
		return list[0]
	}
	return record{vals: map[string]json.RawMessage{}}
}

func setState(d *edit.Doc, st record) error {
	if len(st.keys) == 0 {
		return d.Unset("", "state")
	}
	s := encode([]record{st})
	return d.Set("", "state", s[1:len(s)-1])
}

func rowsIn(root, n *tml.Node) ([]record, bool) {
	attr := rowsAttr(n)
	if attr == "" {
		return nil, false
	}
	v := n.AttrString(attr)
	if k := stateKey(v); k != "" {
		return records(stateOf(root).vals[k])
	}
	return records([]byte(v))
}

func setRows(d *edit.Doc, ptr string, list []record) error {
	n := d.Root().At(ptr)
	attr := rowsAttr(n)
	k := stateKey(n.AttrString(attr))
	if k == "" {
		return d.Set(ptr, attr, encode(list))
	}
	st := stateOf(d.Root())
	st.vals[k] = json.RawMessage(encode(list))
	return setState(d, st)
}

type link struct{ key, op, field string }

var ops = []struct{ op, name string }{
	{"sum", "All added up"}, {"last", "The last one"}, {"max", "The biggest"}, {"count", "How many rows"},
}

var linkForms = []struct {
	op   string
	form *regexp.Regexp
}{
	{"sum", regexp.MustCompile(`\{round\(sum\(state\.(\w+), '([^'}]*)'\), 2\)\}`)},
	{"sum", regexp.MustCompile(`\{sum\(state\.(\w+), '([^'}]*)'\)\}`)},
	{"max", regexp.MustCompile(`\{max\(state\.(\w+), '([^'}]*)'\)\}`)},
	{"last", regexp.MustCompile(`\{state\.(\w+)\[len\(state\.\w+\)-1\]\.(\w+)\}`)},
	{"count", regexp.MustCompile(`\{len\(state\.(\w+)()\)\}`)},
}

func linkIn(v string) (l link, before, after string, ok bool) {
	for _, f := range linkForms {
		if m := f.form.FindStringSubmatchIndex(v); m != nil {
			return link{v[m[2]:m[3]], f.op, v[m[4]:m[5]]}, v[:m[0]], v[m[1]:], true
		}
	}
	return link{}, "", "", false
}

func (l link) String() string {
	at := "state." + l.key
	switch l.op {
	case "sum":
		return "{round(sum(" + at + ", '" + l.field + "'), 2)}"
	case "max":
		return "{max(" + at + ", '" + l.field + "')}"
	case "last":
		return "{" + at + "[len(" + at + ")-1]." + l.field + "}"
	}
	return "{len(" + at + ")}"
}

func work(list []record, op, field string) (string, bool) {
	data := make([]any, len(list))
	for i := range list {
		data[i] = map[string]any{}
		if v := list[i].at(field); v != nil {
			var x any
			_ = json.Unmarshal(v, &x)
			data[i] = map[string]any{field: x}
		}
	}
	r := rows.Calculate(data, "", field, op)
	return number(r.Value), r.OK
}

func number(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}

func (e *Editor) valueOf(root, n *tml.Node) string {
	v := n.AttrString("value")
	if key, before, after, ok := counterIn(v); ok && isNumber(stateOf(root).vals[key]) {
		return plain(before) + shown(stateOf(root).vals[key]) + plain(after)
	}
	l, before, after, ok := linkIn(v)
	if !ok {
		return plain(v)
	}
	list, _ := records(stateOf(root).vals[l.key])
	s, _ := work(list, l.op, l.field)
	return plain(before) + s + plain(after)
}

type source struct {
	ptr, in string
	name    string
	kind    string
	role    string
	rows    []record
	made    int
	field   string
	fields  []string
	key     string
	file    string
	table   *rows.Table
}

func partName(root *tml.Node, ptr string) (name, box string) {
	for up := ptr; up != ""; {
		up, _ = parentOf(up)
		if c := root.At(up); c.Type == "card" {
			if t := c.AttrString("title"); t != "" && !isLive(t) {
				return plain(t), up
			}
			break
		}
	}
	return word(root.At(ptr).Type), ptr
}

func (e *Editor) sources() []source {
	var out []source
	root := e.doc.Root()
	root.Walk(func(n *tml.Node, ptr string) bool {
		if n.IsText() {
			return true
		}
		list, ok := rowsIn(root, n)
		if !ok {
			return true
		}
		name, box := partName(root, ptr)
		s := source{ptr: box, in: ptr, kind: n.Type, name: name, role: n.AttrString("role"), rows: list}
		if s.role == "" {
			s.role = root.At(box).AttrString("role")
		}
		for i := range list {
			if list[i].sample() {
				s.made++
			}
		}
		for _, c := range columnsOf(n, list) {
			if c.number && c.key != "" {
				s.field = c.key
				break
			}
		}
		if s.field != "" && !fieldName.MatchString(s.field) {
			s.field = ""
		}
		out = append(out, s)
		return true
	})
	return append(out, e.feeds()...)
}

var fieldName = regexp.MustCompile(`^[A-Za-z_]\w*$`)

func (s *source) ops() []string {
	if s.field == "" {
		return []string{"count"}
	}
	return []string{"sum", "last", "max", "count"}
}

func opName(op, kind string) string {
	if op == "count" && kind == "list" {
		return "How many lines"
	}
	for _, o := range ops {
		if o.op == op {
			return o.name
		}
	}
	return ""
}

func slug(root *tml.Node, name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' && b.Len() > 0:
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	key := strings.Trim(b.String(), "_")
	if key == "" {
		key = "rows"
	}
	st := stateOf(root)
	out := key
	for i := 2; st.vals[out] != nil; i++ {
		out = key + strconv.Itoa(i)
	}
	return out
}

func shareRows(d *edit.Doc, in, name string) (string, error) {
	n := d.Root().At(in)
	attr := rowsAttr(n)
	if k := stateKey(n.AttrString(attr)); k != "" {
		return k, nil
	}
	list, ok := rowsIn(d.Root(), n)
	if !ok {
		return "", edit.ErrNoPart
	}
	key := slug(d.Root(), name)
	st := stateOf(d.Root())
	st.keys = append(st.keys, key)
	st.vals[key] = json.RawMessage(encode(list))
	if err := setState(d, st); err != nil {
		return "", err
	}
	return key, d.Set(in, attr, "state."+key)
}

func (s *source) share(d *edit.Doc) (string, error) {
	switch {
	case s.key != "":
		return s.key, nil
	case s.file != "":
		key := keyOfFile(d.Root(), s.file)
		if key == "" {
			key = slug(d.Root(), strings.TrimSuffix(s.name, path.Ext(s.name)))
		}
		return key, setFeed(d, key, s.file, s.table, time.Now())
	}
	return shareRows(d, s.in, s.name)
}

func connect(d *edit.Doc, ptr string, s source, op string) error {
	return d.Group(func() error {
		key, err := s.share(d)
		if err != nil {
			return err
		}
		n := d.Root().At(ptr)
		if isSample(n) {
			if err := d.Unset(ptr, "id"); err != nil {
				return err
			}
		}
		before := ""
		if v := n.AttrString("value"); n.Type == "stat" && op != "count" {
			if _, b, _, ok := linkIn(v); ok {
				before = b
			} else if r := []rune(v); len(r) > 0 && strings.ContainsRune("$£€¥₹", r[0]) {
				before = string(r[0])
			}
		}
		return d.Set(ptr, "value", before+link{key, op, s.field}.String())
	})
}

func usesKey(root *tml.Node, key string) (parts, numbers []string) {
	root.Walk(func(n *tml.Node, ptr string) bool {
		if n.IsText() {
			return true
		}
		if attr := rowsAttr(n); attr != "" && stateKey(n.AttrString(attr)) == key || n.Type == "data" && stateKey(n.AttrString("bind")) == key {
			parts = append(parts, ptr)
		}
		if l, _, _, ok := linkIn(n.AttrString("value")); ok && l.key == key {
			numbers = append(numbers, ptr)
		}
		return true
	})
	return parts, numbers
}

func (e *Editor) settleLinks() error {
	d := e.doc
	st := stateOf(d.Root())
	for _, key := range slices.Clone(st.keys) {
		if _, isRows := records(st.vals[key]); !isRows {
			continue
		}
		parts, numbers := usesKey(d.Root(), key)
		if at, _ := feedOf(d.Root(), key); at != "" && len(parts) == 1 && len(numbers) == 0 {
			if err := dropFeed(d, key); err != nil {
				return err
			}
			st = stateOf(d.Root())
			parts = nil
		} else if len(parts) > 0 || len(numbers) == 0 {
			continue
		}
		for _, ptr := range numbers {
			if err := d.Set(ptr, "value", literal(e.valueOf(d.Root(), d.Root().At(ptr)))); err != nil {
				return err
			}
		}
		delete(st.vals, key)
		st.keys = slices.DeleteFunc(st.keys, func(k string) bool { return k == key })
		if err := setState(d, st); err != nil {
			return err
		}
	}
	return nil
}

func ownRows(d *edit.Doc, ptr string) error {
	var todo []string
	d.Root().At(ptr).Walk(func(n *tml.Node, rel string) bool {
		if attr := rowsAttr(n); attr != "" && stateKey(n.AttrString(attr)) != "" {
			todo = append(todo, ptr+rel)
		}
		return true
	})
	for _, at := range todo {
		n := d.Root().At(at)
		attr := rowsAttr(n)
		key := stateKey(n.AttrString(attr))
		parts, _ := usesKey(d.Root(), key)
		if slices.ContainsFunc(parts, func(p string) bool { return d.Root().At(p).Type == "data" }) {
			continue
		}
		if list, ok := rowsIn(d.Root(), n); ok {
			if err := d.Set(at, attr, encode(list)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Editor) linkWords(n *tml.Node) []string {
	if key, feed := feedOfPart(e.doc.Root(), n); feed != nil {
		name := feedName(feed)
		at := shown(stateOf(e.doc.Root()).vals[key+"_time"])
		return []string{"From " + name + ", " + at, "From " + name, name}
	}
	if key, _, _, ok := counterIn(n.AttrString("value")); ok && !isSample(n) && e.counts(key) {
		return []string{"From a button", "Button"}
	}
	l, _, _, ok := linkIn(n.AttrString("value"))
	if !ok {
		return nil
	}
	root := e.doc.Root()
	parts, _ := usesKey(root, l.key)
	for _, ptr := range parts {
		if n := root.At(ptr); n.Type != "data" {
			name, _ := partName(root, ptr)
			return []string{"From " + name, "From the " + strings.ToLower(word(n.Type)), "Linked"}
		}
	}
	return []string{"Linked"}
}
