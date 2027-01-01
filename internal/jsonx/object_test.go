package jsonx

import (
	"reflect"
	"testing"
)

func TestObjectFields(t *testing.T) {
	var p *int
	for i, got := range []map[string]any{
		Object1("a", nil),
		Object2("a", nil, "b", p),
		Object3("a", nil, "b", p, "c", 3),
		Object4("a", nil, "b", p, "c", 3, "d", []string{"x"}),
		Object([]Field{{"a", nil}, {"b", p}, {"c", 3}, {"d", []string{"x"}}, {"e", map[string]any{"x": false}}}),
	} {
		want := map[string]any{"a": nil, "b": p, "c": 3, "d": []string{"x"}, "e": map[string]any{"x": false}}
		for _, k := range []string{"a", "b", "c", "d", "e"}[i+1:] {
			delete(want, k)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	}
}
