//go:build ignore

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
)

type verbSchema struct {
	Name    string `json:"n"`
	Params  string `json:"p,omitempty"`
	Returns string `json:"r,omitempty"`
	Stream  string `json:"s,omitempty"`
	Render  string `json:"d,omitempty"`
}

func main() {
	raw, err := os.ReadFile("verb_schemas.json")
	if err != nil {
		panic(err)
	}
	var list []verbSchema
	if err := json.Unmarshal(raw, &list); err != nil {
		panic(err)
	}

	var buf bytes.Buffer
	var tmp [binary.MaxVarintLen64]byte
	putUvarint := func(v uint64) {
		n := binary.PutUvarint(tmp[:], v)
		buf.Write(tmp[:n])
	}
	putStr := func(s string) {
		putUvarint(uint64(len(s)))
		buf.WriteString(s)
	}

	putUvarint(uint64(len(list)))
	for _, sc := range list {
		putStr(sc.Name)
		putStr(sc.Params)
		putStr(sc.Returns)
		putStr(sc.Stream)
		putStr(sc.Render)
	}

	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile("verb_schemas.bin.gz", gz.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote verb_schemas.bin.gz: %d raw -> %d gz bytes (%d verbs)\n", buf.Len(), gz.Len(), len(list))
}
