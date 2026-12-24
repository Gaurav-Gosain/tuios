package editor

import (
	"bytes"
	"encoding/json"
	"strings"
)

type record struct {
	keys []string
	vals map[string]json.RawMessage
	one  json.RawMessage
}

func records(raw []byte) ([]record, bool) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil, false
	}
	out := make([]record, 0, len(list))
	for _, item := range list {
		r := record{one: item}
		if item = bytes.TrimSpace(item); len(item) > 0 && item[0] == '{' {
			r = record{vals: map[string]json.RawMessage{}}
			if json.Unmarshal(item, &r.vals) != nil {
				return nil, false
			}
			d := json.NewDecoder(bytes.NewReader(item))
			_, _ = d.Token()
			for d.More() {
				t, err := d.Token()
				if err != nil {
					return nil, false
				}
				k, _ := t.(string)
				r.keys = append(r.keys, k)
				var skip json.RawMessage
				if d.Decode(&skip) != nil {
					return nil, false
				}
			}
		}
		out = append(out, r)
	}
	return out, true
}

func encode(rows []record) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, r := range rows {
		if i > 0 {
			b.WriteByte(',')
		}
		if r.vals == nil {
			b.Write(r.one)
			continue
		}
		b.WriteByte('{')
		for k, key := range r.keys {
			if k > 0 {
				b.WriteByte(',')
			}
			b.Write(jsonText(key))
			b.WriteByte(':')
			b.Write(r.vals[key])
		}
		b.WriteByte('}')
	}
	b.WriteByte(']')
	return b.String()
}

func jsonText(s string) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return bytes.TrimSpace(b.Bytes())
}

func isNumber(raw json.RawMessage) bool {
	var f float64
	return len(raw) > 0 && raw[0] != 'n' && json.Unmarshal(raw, &f) == nil
}

func shown(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && string(raw) != "null" {
		return s
	}
	return string(raw)
}
