package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"tuios.dev/tml"
)

type kept struct {
	From any `json:"from"`
	Now  any `json:"now"`
}

type keeper struct {
	at   string
	keys []string
	from map[string]any
	last map[string]any
}

func newKeeper(file string, doc *tml.Node, state map[string]any) *keeper {
	at, dir := whoIs(file), ownFolder()
	keys := strings.FieldsFunc(doc.AttrString("keep"), func(r rune) bool { return r == ',' || r == ' ' })
	if at == "" || dir == "" || len(keys) == 0 {
		return nil
	}
	k := &keeper{at: filepath.Join(dir, "tml-kept", sum([]byte(oneName(at)))), keys: keys, from: map[string]any{}, last: map[string]any{}}
	for _, key := range keys {
		k.from[key], k.last[key] = state[key], state[key]
	}
	return k
}

func oneName(at string) string {
	for _, end := range []string{".tml", ".exe"} {
		if name, ok := strings.CutSuffix(at, end); ok {
			return name
		}
	}
	return at
}

func (k *keeper) read() map[string]kept {
	out := map[string]kept{}
	b, err := os.ReadFile(k.at)
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (k *keeper) start() map[string]any {
	news := map[string]any{}
	for key, was := range k.read() {
		first, ok := k.from[key]
		if !ok {
			continue
		}
		now := was.Now
		if !reflect.DeepEqual(first, was.From) {
			now = joinRows(first, was.From, was.Now)
		}
		k.last[key] = now
		if !reflect.DeepEqual(first, now) {
			news[key] = now
		}
	}
	return news
}

func (k *keeper) save(state map[string]any) (news map[string]any, err error) {
	same := true
	for _, key := range k.keys {
		same = same && reflect.DeepEqual(state[key], k.last[key])
	}
	if same {
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(k.at), 0o700); err != nil {
		return nil, err
	}
	news = map[string]any{}
	return news, locked(k.at, func() error {
		file, next := k.read(), map[string]any{}
		for _, key := range k.keys {
			next[key] = state[key]
			if reflect.DeepEqual(state[key], k.last[key]) {
				continue
			}
			if was, ok := file[key]; ok && !reflect.DeepEqual(was.Now, k.last[key]) {
				if next[key] = joinRows(state[key], k.last[key], was.Now); !reflect.DeepEqual(next[key], state[key]) {
					news[key] = next[key]
				}
			}
			file[key] = kept{k.from[key], next[key]}
		}
		b, err := json.Marshal(file)
		if err != nil {
			return err
		}
		t, err := os.CreateTemp(filepath.Dir(k.at), ".kept-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(t.Name()) }()
		_, err = t.Write(b)
		if err = errors.Join(err, t.Close()); err == nil {
			err = os.Rename(t.Name(), k.at)
		}
		if err == nil {
			k.last = next
		}
		return err
	})
}

func joinRows(mine, base, theirs any) any {
	a, ok := mine.([]any)
	b, also := theirs.([]any)
	if !ok || !also {
		return mine
	}
	old, _ := base.([]any)
	out := append([]any{}, a...)
	for _, row := range b {
		if !holds(old, row) && !holds(a, row) {
			out = append(out, row)
		}
	}
	return out
}

func holds(rows []any, row any) bool {
	for _, r := range rows {
		if reflect.DeepEqual(r, row) {
			return true
		}
	}
	return false
}
