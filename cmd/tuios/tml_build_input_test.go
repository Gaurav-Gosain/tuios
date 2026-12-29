package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/tmlpack"
)

func TestTMLBuildKeepsBothInputs(t *testing.T) {
	dir := t.TempDir()
	design, runner := filepath.Join(dir, "page.tml"), filepath.Join(dir, "runner")
	const raw = tmlpack.Marker + "linux/amd64."
	for file, content := range map[string]string{design: exportExample, runner: raw} {
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ name, out, want string }{{"-", design, "design"}, {design, design, "design"}, {design, runner, "runner"}} {
		in, err := os.Open(design)
		if err != nil {
			t.Fatal(err)
		}
		cmd := newTMLBuildCommand()
		cmd.SetArgs([]string{tc.name, "--os", "linux", "--arch", "amd64", "--runner", runner, "-o", tc.out})
		cmd.SetIn(in)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		err = cmd.Execute()
		_ = in.Close()
		if err == nil || !strings.Contains(err.Error(), "is the "+tc.want) {
			t.Fatalf("The command did not protect the %s. Got %v.", tc.want, err)
		}
	}
	for file, want := range map[string]string{design: exportExample, runner: raw} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Fatalf("The command changed %s. Error %v.", file, err)
		}
	}
}
