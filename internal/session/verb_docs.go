package session

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"maps"
	"path"
	"sync"
	"sync/atomic"

	_ "embed"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

//go:generate go run ../tarpack/gen.go verbdocs.tar.gz *.verbs.json

//go:embed verbdocs.tar.gz
var verbDocsArchive []byte

type verbDocText struct {
	Description string          `json:"description"`
	Params      []verbFieldText `json:"params,omitempty"`
	Returns     []verbFieldText `json:"returns,omitempty"`
	Examples    []string        `json:"examples"`
}

type verbFieldText struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func verbDocTexts() map[string]verbDocText {
	verbDocsDecoded.Store(true)
	docs, err := decodeVerbDocs(verbDocsArchive)
	if err != nil {
		LogBasic("verb docs: %v", err)
	}
	return docs
}

var verbDocMemo sync.Map

func verbDocTextFor(verb string) verbDocText {
	if doc, ok := verbDocMemo.Load(verb); ok {
		return doc.(verbDocText)
	}
	doc := readVerbDocText(verb)
	if doc.Description != "" {
		verbDocMemo.Store(verb, doc)
	}
	return doc
}

func readVerbDocText(verb string) verbDocText {
	verbDocsDecoded.Store(true)
	zr, err := gzip.NewReader(bytes.NewReader(verbDocsArchive))
	if err != nil {
		LogBasic("verb docs: %v", err)
		return verbDocText{}
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	needle := []byte(`"` + verb + `"`)
	var buf bytes.Buffer
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return verbDocText{}
		}
		if err != nil {
			LogBasic("verb docs: %v", err)
			return verbDocText{}
		}
		if hdr.Typeflag != tar.TypeReg || path.Ext(hdr.Name) != ".json" {
			continue
		}
		buf.Reset()
		if _, err := io.Copy(&buf, tr); err != nil {
			LogBasic("verb docs: %v", err)
			return verbDocText{}
		}
		if !bytes.Contains(buf.Bytes(), needle) {
			continue
		}
		var part map[string]verbDocText
		if err := jsonx.Unmarshal(buf.Bytes(), &part); err != nil {
			continue
		}
		if doc, ok := part[verb]; ok {
			return doc
		}
	}
}

var verbDocsDecoded atomic.Bool

func decodeVerbDocs(archive []byte) (map[string]verbDocText, error) {
	files, err := tarpack.Unpack(archive)
	if err != nil {
		return nil, err
	}
	docs := map[string]verbDocText{}
	for name, data := range files {
		if path.Ext(name) != ".json" {
			continue
		}
		var part map[string]verbDocText
		if err := jsonx.Unmarshal(data, &part); err != nil {
			return docs, err
		}
		maps.Copy(docs, part)
	}
	return docs, nil
}

func withDescriptions(fields []verbParam, text []verbFieldText) []verbParam {
	if fields == nil {
		return nil
	}
	out := make([]verbParam, len(fields))
	copy(out, fields)
	for i := range out {
		if i < len(text) && text[i].Name == out[i].Name {
			out[i].Description = text[i].Description
		}
	}
	return out
}
