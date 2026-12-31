package editor

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

const mostSamples = 8

func share(d edit.Doc, own bool) (src []byte, left int, err error) {
	gone, safe := []string{}, cleanerFor(d.Root())
	for {
		at, drops, set := outsideOf(d.Root())
		if at == "" {
			break
		}
		n := d.Root().At(at)
		switch {
		case n.Type == "data":
			gone = append(gone, stateKey(n.AttrString("bind")))
			err = d.Remove(at)
		case drops:
			left++
			err = drop(&d, at)
		default:
			for _, a := range set {
				if a.value == "" {
					err = d.Unset(at, a.name)
				} else {
					err = d.Set(at, a.name, a.value)
				}
				if err != nil {
					return nil, 0, err
				}
			}
		}
		if err != nil {
			return nil, 0, err
		}
	}
	if err := forgetFeeds(&d, gone); err != nil {
		return nil, 0, err
	}
	if err := forgetState(&d, stateOf(d.Root()).keys); err != nil {
		return nil, 0, err
	}
	if !own {
		if err := makeUp(&d); err != nil {
			return nil, 0, err
		}
	}
	root := safe.clean(d.Root())
	if s := safe.left(root); s != "" {
		return nil, left, plainSentence("Your friend must not get this: " + cut(s, 40) + ". Take it out of your app, then try again.")
	}
	src = tml.FormatXML(root)
	limits := tml.PersonLimits()
	_, _, err = tml.Check(src, &tml.ValidateOptions{Limits: &limits})
	return src, left, err
}

type attrChange struct{ name, value string }

func outsideOf(root *tml.Node) (at string, drops bool, set []attrChange) {
	found := false
	root.Walk(func(n *tml.Node, ptr string) bool {
		if found || n.IsText() {
			return !found
		}
		if n.Type == "data" {
			at, found = ptr, true
			return false
		}
		for _, a := range n.Attrs {
			text := a.Value.Text()
			switch {
			case a.Name == "src" && !strings.HasPrefix(text, "data:"):
				at, drops, found = ptr, true, true
			case a.Name == "href" && strings.HasPrefix(text, "file:"):
				set = append(set, attrChange{a.Name, ""})
			case strings.HasPrefix(a.Name, "on-"):
				safe, ok := safeActions(text)
				if ok {
					continue
				}
				if safe == "" && n.Type == "button" {
					at, drops, found = ptr, true, true
				}
				set = append(set, attrChange{a.Name, safe})
			}
		}
		if len(set) > 0 {
			at, found = ptr, true
		}
		return !found
	})
	return at, drops, set
}

func safeActions(src string) (safe string, all bool) {
	acts, err := tml.ParseActions(src)
	if err != nil {
		return "", false
	}
	var keep []string
	for i, a := range acts {
		end := len(src)
		if i+1 < len(acts) {
			end = acts[i+1].Off
		}
		switch {
		case a.Name == "run", a.Name == "refresh", a.Name == "pane", a.Name == "open" && strings.HasPrefix(a.Literal(0), "file:"):
		default:
			keep = append(keep, strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(src[a.Off:end]), ";")))
		}
	}
	return strings.Join(keep, "; "), len(keep) == len(acts)
}

func forgetFeeds(d *edit.Doc, keys []string) error {
	st := stateOf(d.Root())
	var extra []string
	for _, k := range keys {
		for _, end := range []string{"_time", "_at", "_error"} {
			if _, ok := st.vals[k+end]; ok {
				st.vals[k+end] = json.RawMessage(`""`)
				extra = append(extra, k+end)
			}
		}
	}
	if len(extra) == 0 {
		return nil
	}
	if err := setState(d, st); err != nil {
		return err
	}
	return forgetState(d, extra)
}

func usedWords(root *tml.Node) map[string]bool {
	out := map[string]bool{"": true}
	take := func(s string) {
		for _, q := range quotedWords().FindAllString(s, -1) {
			out[unquote(q[1:len(q)-1])] = true
		}
	}
	root.Walk(func(n *tml.Node, _ string) bool {
		take(n.Text)
		for _, a := range n.Attrs {
			switch {
			case a.Name == "state" || rowsAttr(n) == a.Name:
			case n.Type == "select" && a.Name == "options":
				for _, o := range optionsOf(a.Value.Text()) {
					out[o] = true
				}
			default:
				take(a.Value.Text())
			}
		}
		out[n.AttrString("id")] = true
		return true
	})
	return out
}

func optionsOf(s string) []string {
	var list []any
	if json.Unmarshal([]byte(s), &list) != nil {
		list = nil
		for w := range strings.SplitSeq(s, ",") {
			list = append(list, strings.TrimSpace(w))
		}
	}
	var out []string
	for _, x := range list {
		switch v := x.(type) {
		case string:
			out = append(out, v)
		case map[string]any:
			s, _ := v["value"].(string)
			out = append(out, s)
		}
	}
	return out
}

func namesIn(root *tml.Node) map[string]bool {
	out := map[string]bool{}
	root.Walk(func(n *tml.Node, _ string) bool {
		all := n.Text
		for _, a := range n.Attrs {
			if a.Name != "state" {
				all += " " + a.Value.Text()
			}
		}
		for _, w := range nameWords().FindAllString(all, -1) {
			out[w] = true
		}
		return true
	})
	return out
}

func madeUpState(raw json.RawMessage, used, named map[string]bool) json.RawMessage {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return json.RawMessage("null")
	}
	var change func(v any) any
	change = func(v any) any {
		switch x := v.(type) {
		case string:
			if !used[x] {
				return "Sample"
			}
		case float64:
			return 0
		case []any:
			for i := range x {
				x[i] = change(x[i])
			}
		case map[string]any:
			for k := range x {
				if x[k] = change(x[k]); !named[k] && !used[k] {
					delete(x, k)
				}
			}
		}
		return v
	}
	b, err := json.Marshal(change(v))
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

func makeUp(d *edit.Doc) error {
	st, used, named := stateOf(d.Root()), usedWords(d.Root()), namesIn(d.Root())
	for _, k := range st.keys {
		if list, ok := records(st.vals[k]); ok {
			st.vals[k] = json.RawMessage(encode(samplesFor(list)))
		} else {
			st.vals[k] = madeUpState(st.vals[k], used, named)
		}
	}
	if len(st.keys) > 0 {
		if err := setState(d, st); err != nil {
			return err
		}
	}
	type change struct{ ptr, name, value string }
	var todo []change
	mark := map[string]bool{}
	d.Root().Walk(func(n *tml.Node, ptr string) bool {
		if n.IsText() {
			return true
		}
		for _, a := range n.Attrs {
			v := a.Value.Text()
			switch {
			case a.Name == "state" || strings.HasPrefix(a.Name, "on-"):
			case n.Type == "image" && a.Name == "src" && !isSample(n):
				todo = append(todo, change{ptr, "src", hills})
				mark[ptr] = n.AttrString("id") == ""
			case strings.HasPrefix(strings.TrimSpace(v), "["):
				if list, ok := records([]byte(v)); ok {
					todo = append(todo, change{ptr, a.Name, encode(samplesFor(list))})
				}
			case (a.Name == "value" || a.Name == "delta") && !isLive(v) && !isSample(n):
				switch n.Type {
				case "stat", "gauge", "progress", "item":
					if s := otherDigits(v); s != v {
						todo = append(todo, change{ptr, a.Name, s})
						mark[ptr] = a.Name == "value" && (n.Type == "stat" || n.Type == "gauge") && n.AttrString("id") == ""
					}
				}
			}
		}
		return true
	})
	for _, c := range todo {
		if err := d.Set(c.ptr, c.name, c.value); err != nil {
			return err
		}
		if mark[c.ptr] {
			mark[c.ptr] = false
			if err := d.Set(c.ptr, "id", freshSample(d.Root())); err != nil {
				return err
			}
		}
	}
	return nil
}

func otherDigits(s string) string {
	b, k := []byte(s), 0
	for i, c := range b {
		if c >= '0' && c <= '9' {
			b[i] = "1284756390"[k%10]
			k++
		}
	}
	return string(b)
}

var (
	sampleNumbers = [mostSamples]int{12, 19, 8, 15, 22, 10, 17, 14}
	sampleNames   = [mostSamples]string{"First", "Second", "Third", "Fourth", "Fifth", "Sixth", "Seventh", "Eighth"}
)

func hasRealRecord(list []record) bool {
	for _, r := range list {
		if !r.sample() {
			return true
		}
	}
	return false
}

func samplesFor(list []record) []record {
	if len(list) == 0 || !hasRealRecord(list) {
		return list
	}
	n := max(min(len(list), mostSamples), 3)
	out := make([]record, n)
	if list[0].vals == nil {
		number := true
		for _, r := range list {
			if !isNumber(r.one) {
				number = false
				break
			}
		}
		for i := range out {
			out[i].one = madeUpValue(number, i, 0)
		}
		return out
	}
	for i := range out {
		out[i].vals = map[string]json.RawMessage{sampleKey: json.RawMessage("true")}
	}
	numbers := 0
	for _, key := range list[0].keys {
		if key == sampleKey {
			continue
		}
		words := make([]string, len(list))
		number := true
		for i, r := range list {
			words[i] = shown(r.vals[key])
			number = number && isNumber(r.vals[key])
		}
		_, _, times := tml.NowLabel(words, time.Now())
		for i := range out {
			out[i].keys = append(out[i].keys, key)
			v := madeUpValue(number, i, numbers)
			if i < len(list) && (times || (key == "role" || key == "color") && slices.Contains(tml.Roles(), words[i])) {
				v = jsonText(words[i])
			}
			out[i].vals[key] = v
		}
		if number {
			numbers++
		}
	}
	for i := range out {
		out[i].keys = append(out[i].keys, sampleKey)
	}
	return out
}

func madeUpValue(number bool, i, shift int) json.RawMessage {
	if number {
		return json.RawMessage(strconv.Itoa(sampleNumbers[(i+3*shift)%mostSamples]))
	}
	return jsonText(sampleNames[i%mostSamples])
}
