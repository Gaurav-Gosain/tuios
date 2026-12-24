//go:build unix

package main

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestThePersonCheckDialsOnlySocketsInPrivateFolders(t *testing.T) {
	rt, err := os.MkdirTemp("", "mp3g")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rt) })
	t.Setenv("XDG_RUNTIME_DIR", rt)
	t.Setenv("TUIOS_SERVER", "")
	base := filepath.Join(rt, "tuios")
	named := filepath.Join(base, "servers", "x")
	if err := os.MkdirAll(named, 0o700); err != nil {
		t.Fatal(err)
	}
	listen := func(dir string) string {
		sock := filepath.Join(dir, "tuios.sock")
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return sock
	}
	top, inner := listen(base), listen(named)

	rows := []struct {
		name string
		dir  string
		want []string
	}{
		{"all folders private", "", []string{top, inner}},
		{"an open named folder", named, []string{top}},
		{"an open servers folder", filepath.Dir(named), []string{top}},
		{"an open base folder", base, nil},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if r.dir != "" {
				if err := os.Chmod(r.dir, 0o755); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(r.dir, 0o700) })
			}
			got, err := liveDaemonSockets()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, r.want) {
				t.Fatalf("liveDaemonSockets() = %q, want %q", got, r.want)
			}
		})
	}
}

func TestDaemonErrorTextLosesControlBytes(t *testing.T) {
	in := "denied\x1b]52;c;cHduZWQ=\x07 \xc2\x9b2J\x7f\r\nnext line"
	want := "denied]52;c;cHduZWQ= 2J\nnext line"
	if got := printableText(in); got != want {
		t.Fatalf("printableText(%q) = %q, want %q", in, got, want)
	}
}
