//go:build ignore

package main

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"os/exec"
)

func main() {
	raw, err := os.ReadFile("options_specs.json")
	if err != nil {
		log.Fatal(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		log.Fatal(err)
	}
	cmd := exec.Command("bzip2", "-9", "-c")
	cmd.Stdin = &compact
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("options_specs.json.bz2", out, 0o644); err != nil {
		log.Fatal(err)
	}
}
