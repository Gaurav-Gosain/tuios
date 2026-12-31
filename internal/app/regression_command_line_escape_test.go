package app

import "testing"

func TestCommandLineFinalEscape(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"end\\ ", "end "},
		{"end\\   ", "end "},
		{"end\\\\  ", "end\\"},
		{"end\\\\\\  ", "end\\ "},
		{"end\\\t", "end\t"},
		{"'end '  ", "end "},
		{"\"end \"  ", "end "},
		{"end\u00a0", "end\u00a0"},
	} {
		line, ok := commandLineQuery(":send-text " + tc.input)
		got, why := splitCommandLine(line)
		if !ok || why != "" || len(got) != 2 || got[1] != tc.want {
			t.Errorf("input %q gave %q (%s), want final argument %q", tc.input, got, why, tc.want)
		}
	}
	line, _ := commandLineQuery(":send-text end\\")
	if args, why := splitCommandLine(line); why == "" || len(args) != 0 {
		t.Errorf("incomplete escape gave %q without a clear error", args)
	}
}
