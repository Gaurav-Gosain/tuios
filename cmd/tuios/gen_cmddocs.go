//go:build ignore

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"log"
	"os"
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

	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := zw.Write(flat.Bytes()); err != nil {
		log.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("cmddocs.bin.gz", buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}
