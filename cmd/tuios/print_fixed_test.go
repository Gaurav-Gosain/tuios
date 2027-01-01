package main

import (
	"bytes"
	"io"
	"testing"
)

func TestFixedPrint(t *testing.T) {
	var buf bytes.Buffer
	n, err := cliWrite(&buf, "100%\n")
	if err != nil || n != 5 {
		t.Fatalf("write returned %d, %v", n, err)
	}
	cliFprintf1(&buf, "%s", "a")
	cliFprintf2(&buf, "%[2]d%[1]s", "b", 2)
	cliFprintf3(&buf, "%*.*s", 3, 2, "cde")
	cliFprintf4(&buf, "%d %s %v %q", 4, "e", nil, "f")
	const want = "100%\na2b cd4 e <nil> \"f\""
	if got := buf.String(); got != want {
		t.Fatalf("writer got %q, want %q", got, want)
	}
	got := captureStdout(t, func() {
		cliWriteStdout("100%\n")
		cliPrintf1("%s", "a")
		cliPrintf2("%[2]d%[1]s", "b", 2)
		cliPrintf3("%*.*s", 3, 2, "cde")
		cliPrintf4("%d %s %v %q", 4, "e", nil, "f")
	})
	if got != want {
		t.Fatalf("stdout got %q, want %q", got, want)
	}
	r, w := io.Pipe()
	_ = r.Close()
	defer w.Close()
	if n, err := cliFprintf1(w, "%s", "x"); n != 0 || err != io.ErrClosedPipe {
		t.Fatalf("format to closed pipe returned %d, %v", n, err)
	}
	if n, err := cliWrite(w, "x\n"); n != 0 || err != io.ErrClosedPipe {
		t.Fatalf("write to closed pipe returned %d, %v", n, err)
	}
}
