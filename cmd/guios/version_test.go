package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

func TestVersionCommand(t *testing.T) {
	args, version, stdout := os.Args, client.Version, os.Stdout
	defer func() { os.Args, client.Version, os.Stdout = args, version, stdout }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	os.Stdout = w
	client.Version = "guios"
	os.Args = []string{"guios", "--version"}
	main()
	w.Close()
	var b strings.Builder
	if _, err := io.Copy(&b, r); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(b.String()); !strings.HasPrefix(got, "guios dev ") && !strings.HasPrefix(got, "guios v") {
		t.Fatalf("version = %q", got)
	}
}
