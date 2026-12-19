package cli

import (
	"reflect"
	"testing"
)

func TestReadOutputFormats(t *testing.T) {
	for _, c := range []struct {
		format, out string
		want        any
	}{
		{"json", `{"a": [1, 2]}`, map[string]any{"a": []any{1.0, 2.0}}},
		{"lines", "one\r\n\ntwo\n", []any{"one", "two"}},
		{"csv", "pod,cpu\napi,120\nweb,x\n", []any{map[string]any{"pod": "api", "cpu": 120.0}, map[string]any{"pod": "web", "cpu": "x"}}},
		{"", "text\n\n", "text"},
	} {
		got, err := readOutput([]byte(c.out), c.format)
		if err != nil {
			t.Fatalf("%s: %v", c.format, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %#v, want %#v", c.format, got, c.want)
		}
	}
	if _, err := readOutput([]byte("{"), "json"); err == nil {
		t.Error("broken JSON gave no error")
	}
}
