package transcriptview

import (
	"regexp"
	"testing"
)

func TestTranscriptPatternsCompileOnce(t *testing.T) {
	for _, tc := range []struct {
		pattern func() *regexp.Regexp
		text    string
	}{
		{pytestLine, "2 passed in 0.1s"},
		{jestLine, "Tests: 2 passed, 2 total"},
		{cargoLine, "test result: ok. 2 passed; 0 failed;"},
		{countLine, "2 passed"},
		{goLine, "--- PASS: TestExample (0.01s)"},
		{diagnostic, "main.go:12:3: undefined variable"},
		{exitLine, "Process exited with code 1"},
		{tailPipe, "go test ./... 2>&1 | tail -n 10"},
	} {
		re := tc.pattern()
		if !re.MatchString(tc.text) {
			t.Errorf("%q does not match %v", tc.text, re)
		}
		if re != tc.pattern() {
			t.Errorf("compiled %v again", re)
		}
	}
}
