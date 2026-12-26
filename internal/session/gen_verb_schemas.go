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

type errorCode struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

func writeGZ(path string, raw []byte) int {
	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := w.Write(raw); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, gz.Bytes(), 0o644); err != nil {
		panic(err)
	}
	return gz.Len()
}

func putStr(buf *bytes.Buffer, tmp *[binary.MaxVarintLen64]byte, s string) {
	n := binary.PutUvarint(tmp[:], uint64(len(s)))
	buf.Write(tmp[:n])
	buf.WriteString(s)
}

func genVerbSchemas() {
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
	n := binary.PutUvarint(tmp[:], uint64(len(list)))
	buf.Write(tmp[:n])
	for _, sc := range list {
		putStr(&buf, &tmp, sc.Name)
		putStr(&buf, &tmp, sc.Params)
		putStr(&buf, &tmp, sc.Returns)
		putStr(&buf, &tmp, sc.Stream)
		putStr(&buf, &tmp, sc.Render)
	}
	gzLen := writeGZ("verb_schemas.bin.gz", buf.Bytes())
	fmt.Printf("wrote verb_schemas.bin.gz: %d raw -> %d gz bytes (%d verbs)\n", buf.Len(), gzLen, len(list))
}

func genErrorCodes() {
	raw, err := os.ReadFile("error_codes.json")
	if err != nil {
		panic(err)
	}
	var list []errorCode
	if err := json.Unmarshal(raw, &list); err != nil {
		panic(err)
	}

	var buf bytes.Buffer
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], uint64(len(list)))
	buf.Write(tmp[:n])
	for _, e := range list {
		putStr(&buf, &tmp, e.Code)
		putStr(&buf, &tmp, e.Description)
	}
	gzLen := writeGZ("error_codes.bin.gz", buf.Bytes())
	fmt.Printf("wrote error_codes.bin.gz: %d raw -> %d gz bytes (%d codes)\n", buf.Len(), gzLen, len(list))
}

func main() {
	genVerbSchemas()
	genErrorCodes()
}
