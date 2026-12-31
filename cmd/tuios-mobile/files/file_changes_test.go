package files

import (
	"encoding/json"
	"testing"
)

func TestFileChangesDuringPreview(t *testing.T) {
	for _, tc := range []struct {
		last string
		ok   bool
	}{
		{`{"content":"Yw==","size":3}`, true},
		{`{"content":"ZA==","size":2}`, false},
		{`{"content":"","size":3}`, false},
		{`{"content":"Y2Q=","size":3}`, false},
	} {
		s := &Store{o: Options{Call: func(_, _ string, p map[string]any, out any) error {
			data := tc.last
			if p["offset"] == int64(0) {
				data = `{"content":"YWI=","size":3}`
			}
			return json.Unmarshal([]byte(data), out)
		}}}
		b, err := s.Bytes(t.Context(), "studio", "report", 3)
		if tc.ok && (err != nil || string(b) != "abc") {
			t.Errorf("The complete file gave %q and %v.", b, err)
		}
		if !tc.ok && (err == nil || len(b) != 0) {
			t.Errorf("The preview accepted %q after the file changed.", b)
		}
	}
}
