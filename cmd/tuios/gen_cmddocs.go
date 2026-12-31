//go:build ignore

package main

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
)

func main() {
	raw, err := os.ReadFile("cmd_docs.json")
	if err != nil {
		log.Fatal(err)
	}
	var m map[string]struct {
		Long    string `json:"long,omitempty"`
		Example string `json:"example,omitempty"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		log.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var flat bytes.Buffer
	for _, k := range keys {
		d := m[k]
		if strings.ContainsAny(k, "\x00\x1e") || strings.ContainsAny(d.Long, "\x00\x1e") || strings.ContainsAny(d.Example, "\x00\x1e") {
			log.Fatalf("doc entry %q contains reserved separator byte", k)
		}
		flat.WriteByte(0x1e)
		flat.WriteString(k)
		flat.WriteByte(0)
		flat.WriteString(d.Long)
		flat.WriteByte(0)
		flat.WriteString(d.Example)
	}

	cmd := exec.Command("bzip2", "-9", "-c")
	cmd.Stdin = &flat
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("cmddocs.bin.bz2", out, 0o644); err != nil {
		log.Fatal(err)
	}
}
