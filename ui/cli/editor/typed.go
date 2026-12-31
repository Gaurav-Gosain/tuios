package editor

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

const typedKey = "_new"

func keptKeys(root *tml.Node) []string {
	return strings.FieldsFunc(root.AttrString("keep"), func(r rune) bool { return r == ',' || r == ' ' })
}

func setKept(d *edit.Doc, keys []string) error {
	if len(keys) == 0 {
		return d.Unset("", "keep")
	}
	return d.Set("", "keep", strings.Join(keys, ","))
}

func newKept(d *edit.Doc, name string, rows json.RawMessage) (string, error) {
	key := slug(d.Root(), name)
	st := stateOf(d.Root())
	for i := 2; st.vals[key+typedKey] != nil; i++ {
		key = slug(d.Root(), name+strconv.Itoa(i))
	}
	if err := addState(d, key, rows); err != nil {
		return "", err
	}
	if err := addState(d, key+typedKey, json.RawMessage(`""`)); err != nil {
		return "", err
	}
	return key, setKept(d, append(keptKeys(d.Root()), key))
}

func takesTyping(n *tml.Node) int {
	form, list := false, -1
	for i, c := range n.Children {
		form = form || c.Type == "form"
		if c.Type == "list" && list < 0 {
			list = i
		}
	}
	if !form {
		return -1
	}
	return list
}

func ownKept(d *edit.Doc, ptr string) error {
	for _, key := range keptKeys(d.Root()) {
		type change struct{ ptr, name, value string }
		var todo []change
		uses := regexp.MustCompile(`\b` + key + `(_new)?\b`)
		d.Root().At(ptr).Walk(func(n *tml.Node, rel string) bool {
			for _, a := range n.Attrs {
				if v := a.Value.Text(); a.Value.Kind == tml.KindString && (strings.Contains(v, "state."+key) || a.Name == "name" && v == key) {
					todo = append(todo, change{ptr + rel, a.Name, v})
				}
			}
			return true
		})
		if len(todo) == 0 {
			continue
		}
		to, err := newKept(d, key, stateOf(d.Root()).vals[key])
		if err != nil {
			return err
		}
		for _, c := range todo {
			if err := d.Set(c.ptr, c.name, uses.ReplaceAllString(c.value, to+"$1")); err != nil {
				return err
			}
		}
	}
	return nil
}

func settleKept(d *edit.Doc) error {
	keys := keptKeys(d.Root())
	src := d.Source()
	left := slices.DeleteFunc(slices.Clone(keys), func(key string) bool {
		parts, _ := usesKey(d.Root(), key)
		return len(parts) == 0 && !regexp.MustCompile(`state\.`+regexp.QuoteMeta(key)+`\b`).Match(src)
	})
	if len(left) == len(keys) {
		return nil
	}
	if err := setKept(d, left); err != nil {
		return err
	}
	for _, key := range keys {
		if !slices.Contains(left, key) {
			if err := forgetState(d, []string{key, key + typedKey}); err != nil {
				return err
			}
		}
	}
	return nil
}
