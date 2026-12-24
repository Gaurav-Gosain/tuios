package transcriptview

import "testing"

func TestFailureLine(t *testing.T) {
	for _, tc := range []struct{ output, want string }{
		{"progress\n  error: unknown name\r\nmore", "error: unknown name"},
		{"loading\nmain.go:31:4: bad value\nstack", "main.go:31:4: bad value"},
		{"\n  file missing\ndetails", "file missing"},
		{"", ""},
	} {
		if got := FailureLine(tc.output); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
