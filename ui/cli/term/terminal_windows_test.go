package term

import (
	"os"
	"testing"
)

func TestPipedConsoleInput(t *testing.T) {
	for _, name := range []string{"CONIN$", "CONOUT$"} {
		f, err := os.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			t.Skipf("the test needs a Windows console: %v", err)
		}
		_ = f.Close()
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()
	input, _, restore, err := openTerminal()
	if err != nil {
		t.Fatal(err)
	}
	defer restore()
	if !IsTerminal(input) || input == r || os.Stdin != r {
		t.Fatal("the console must read keys separately from piped data")
	}
}
