package editor

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

type keptValue struct{ name, stand, value string }

type hidden struct {
	values []keptValue
	words  []keptValue
	state  string
	was    record
	keys   []string
	cut    map[string][]string
}

var (
	noteIn = regexp.MustCompile(`(?s)<!--.*?-->`)
)

func outside(a tml.Attr) bool {
	if !strings.HasPrefix(a.Name, "on-") {
		return false
	}
	_, safe := safeActions(a.Value.Text())
	return !safe || strings.Contains(a.Value.Text(), "open(")
}

func hide(base edit.Doc) (edit.Doc, hidden, error) {
	k := hidden{state: base.Root().AttrString("state"), was: stateOf(base.Root())}
	d, todo := base, []struct{ ptr, name, stand string }{}
	keep := func(ptr string, a tml.Attr, before, after string) {
		stand := before + "kept-" + strconv.Itoa(len(k.values)) + after
		k.values = append(k.values, keptValue{a.Name, stand, a.Value.Text()})
		todo = append(todo, struct{ ptr, name, stand string }{ptr, a.Name, stand})
	}
	d.Root().Walk(func(n *tml.Node, ptr string) bool {
		for _, a := range n.Attrs {
			switch {
			case n.Type == "data" && (a.Name == "cmd" || a.Name == "file"):
				keep(ptr, a, "", "")
			case a.Name == "src", a.Name == "href":
				keep(ptr, a, "file:", "")
			case outside(a):
				keep(ptr, a, "say('", "')")
			}
		}
		return true
	})
	for _, t := range todo {
		if err := d.Set(t.ptr, t.name, t.stand); err != nil {
			return d, k, err
		}
	}
	k.cut = map[string][]string{}
	shown, text := record{vals: map[string]json.RawMessage{}}, textIn(d.Root())
	for _, key := range k.was.keys {
		if usesState(d.Root(), key) {
			shown.keys, shown.vals[key] = append(shown.keys, key), k.withoutUnused(key, text)
		} else {
			k.keys = append(k.keys, key)
		}
	}
	if len(k.keys)+len(k.cut) > 0 {
		if err := setState(&d, shown); err != nil {
			return d, k, err
		}
	}
	word := func(end string) func(string) string {
		return func(s string) string {
			for _, w := range k.words {
				if w.value == s {
					return w.stand
				}
			}
			stand := "kept_" + strconv.Itoa(len(k.words)) + end
			k.words = append(k.words, keptValue{stand: stand, value: s})
			return stand
		}
	}
	src := noteIn.ReplaceAllStringFunc(string(d.Source()), func(s string) string { return "<!-- " + word("_note")(s) + " -->" })
	src = hideFiles(src, word("_file"))
	if src == string(d.Source()) {
		return d, k, nil
	}
	sent, err := edit.Open([]byte(src))
	if err != nil {
		return d, k, err
	}
	return *sent, k, nil
}

func textIn(root *tml.Node) string {
	var b strings.Builder
	root.Walk(func(n *tml.Node, _ string) bool {
		b.WriteString(n.Text)
		b.WriteByte('\n')
		for _, a := range n.Attrs {
			if a.Name != "state" {
				b.WriteString(a.Value.Text())
				b.WriteByte('\n')
			}
		}
		return true
	})
	return b.String()
}

func (k hidden) withoutUnused(key, text string) json.RawMessage {
	raw := k.was.vals[key]
	list, ok := records(raw)
	if !ok {
		return raw
	}
	var gone []string
	for i, r := range list {
		if r.vals == nil {
			return raw
		}
		list[i].keys = slices.DeleteFunc(slices.Clone(r.keys), func(name string) bool {
			if name == sampleKey || name == "role" || strings.Contains(text, name) {
				return false
			}
			if !slices.Contains(gone, name) {
				gone = append(gone, name)
			}
			return true
		})
	}
	if len(gone) == 0 {
		return raw
	}
	k.cut[key] = gone
	return json.RawMessage(encode(list))
}

func (k hidden) columnsBack(key string, raw json.RawMessage) json.RawMessage {
	was, _ := records(k.was.vals[key])
	now, ok := records(raw)
	gone := k.cut[key]
	if !ok || len(gone) == 0 {
		return raw
	}
	used := make([]bool, len(was))
	same := func(a, b record) bool {
		for _, name := range b.keys {
			if !slices.Contains(gone, name) && !sameJSON(a.vals[name], b.vals[name]) {
				return false
			}
		}
		return true
	}
	for i, r := range now {
		if r.vals == nil {
			continue
		}
		at := -1
		for j, o := range was {
			if at < 0 && !used[j] && same(r, o) {
				at = j
			}
		}
		if at < 0 && len(now) == len(was) && !used[i] {
			at = i
		}
		if at < 0 {
			continue
		}
		used[at] = true
		for _, name := range gone {
			if v, ok := was[at].vals[name]; ok {
				if _, there := r.vals[name]; !there {
					r.keys = append(r.keys, name)
				}
				r.vals[name] = v
			}
		}
		now[i] = r
	}
	return json.RawMessage(encode(now))
}

func usesState(root *tml.Node, key string) bool {
	at := regexp.MustCompile(`state(\.|\[\s*['"])` + regexp.QuoteMeta(key) + `(\W|$)`)
	found := false
	root.Walk(func(n *tml.Node, _ string) bool {
		found = found || n.IsText() && at.MatchString(n.Text)
		for _, a := range n.Attrs {
			found = found || a.Name != "state" && at.MatchString(a.Value.Text())
		}
		return !found
	})
	return found
}

func (k hidden) wordsBack(s string) string {
	for i := len(k.words) - 1; i >= 0; i-- {
		w := k.words[i]
		if strings.HasSuffix(w.stand, "_note") {
			s = strings.ReplaceAll(s, "<!-- "+w.stand+" -->", w.value)
		}
		s = strings.ReplaceAll(s, w.stand, w.value)
	}
	return s
}

func (k hidden) back(d *edit.Doc) error {
	for {
		at, put := "", keptValue{}
		d.Root().Walk(func(n *tml.Node, ptr string) bool {
			for _, v := range k.values {
				if at == "" && n.AttrString(v.name) == v.stand {
					at, put = ptr, v
				}
			}
			return at == ""
		})
		if at == "" {
			break
		}
		if err := d.Set(at, put.name, put.value); err != nil {
			return err
		}
	}
	if len(k.keys)+len(k.cut) == 0 {
		return nil
	}
	now := stateOf(d.Root())
	for key := range k.cut {
		if raw, ok := now.vals[key]; ok {
			now.vals[key] = k.columnsBack(key, raw)
		}
	}
	for _, key := range k.keys {
		if _, ok := now.vals[key]; !ok {
			now.keys = append(now.keys, key)
		}
		now.vals[key] = k.was.vals[key]
	}
	if sameJSON(now.vals, k.was.vals) {
		return d.Set("", "state", k.state)
	}
	return setState(d, now)
}

func sameJSON(a, b any) bool {
	var x, y any
	p, _ := json.Marshal(a)
	q, _ := json.Marshal(b)
	return bytes.Equal(p, q) || json.Unmarshal(p, &x) == nil && json.Unmarshal(q, &y) == nil && reflect.DeepEqual(x, y)
}

var quotedWords = regexp.MustCompile(`'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`)

func changes(expr string) bool {
	return strings.ContainsFunc(quotedWords.ReplaceAllString(expr, ""), func(r rune) bool { return r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' })
}

func sameReach(was, now *tml.Node) error {
	had, live := reaches(was)
	has, _ := reaches(now)
	for what, n := range has {
		if n > had[what] && (had[what] == 0 || !strings.HasPrefix(what, "src data:")) {
			return errOutside
		}
	}
	if !live {
		return nil
	}
	if !sameJSON(stateOf(was).vals, stateOf(now).vals) {
		return errFeeds
	}
	fed, feeds := feedsOf(was), feedsOf(now)
	for what, n := range feeds {
		if n > fed[what] {
			return errFeeds
		}
	}
	return nil
}

func reaches(root *tml.Node) (out map[string]int, live bool) {
	out = map[string]int{}
	var walk func(n *tml.Node, in string)
	walk = func(n *tml.Node, in string) {
		if n.IsText() {
			return
		}
		if n.Type == "data" {
			out[string(tml.FormatXML(&tml.Node{Type: n.Type, Attrs: n.Attrs}))]++
			return
		}
		for _, name := range []string{"items", "each", "as"} {
			if v, ok := n.Attr(name); ok {
				in += "\x00" + name + " " + v.Text()
			}
		}
		for _, a := range n.Attrs {
			text := a.Value.Text()
			switch {
			case a.Name == "src", a.Name == "href", a.Name == "cmd", a.Name == "file":
				out[a.Name+" "+text]++
			case strings.HasPrefix(a.Name, "on-"):
				acts, err := tml.ParseActions(text)
				if err != nil {
					out[text]++
				}
				for i, act := range acts {
					end := len(text)
					if i+1 < len(acts) {
						end = acts[i+1].Off
					}
					switch act.Name {
					case "run", "refresh", "pane", "open":
						what := strings.Trim(text[act.Off:end], "; \n\t")
						if changes(strings.TrimPrefix(what, act.Name)) {
							live, what = true, what+in
						}
						out[a.Name+" "+what+"\x00"+n.Type+" "+n.AttrString("title")+n.AttrString("label")+textIn(&tml.Node{Type: "row", Children: n.Children})]++
					}
				}
			}
		}
		for _, c := range n.Children {
			walk(c, in)
		}
	}
	walk(root, "")
	return out, live
}

func feedsOf(root *tml.Node) map[string]int {
	out := map[string]int{}
	root.Walk(func(n *tml.Node, _ string) bool {
		_, binds := n.Attr("bind")
		for _, a := range n.Attrs {
			switch a.Name {
			case "bind", "items", "each", "as", "name", "options":
				out[a.Name+" "+a.Value.Text()]++
			case "value", "values", "id", "min", "max", "step":
				if binds || n.Type == "tabs" || n.Type == "tab" {
					out[a.Name+" "+a.Value.Text()]++
				}
			default:
				if strings.HasPrefix(a.Name, "on-") {
					out[a.Name+" "+a.Value.Text()]++
				}
			}
		}
		return true
	})
	return out
}
