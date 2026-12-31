package app

import "testing"

func TestCommandRejectsDanglingEscape(t *testing.T) {
	if args, why := splitCommandLine("kill-session -s work\\"); why == "" || args != nil {
		t.Fatalf("incomplete input became %q", args)
	}
	if args, why := splitCommandLine("show work\\\\"); why != "" || len(args) != 2 || args[1] != "work\\" {
		t.Fatalf("literal backslash: %q, %s", args, why)
	}
}
