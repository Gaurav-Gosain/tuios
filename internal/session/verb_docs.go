package session

import (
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

var (
	verbDocsOnce sync.Once
	verbDocs     map[string]verbDocText
)

func verbDocTexts() map[string]verbDocText {
	verbDocsOnce.Do(func() {
		verbDocsDecoded.Store(true)
		docs, err := decodeVerbDocs(verbDocsArchive)
		if err != nil {
			LogBasic("verb docs: %v", err)
		}
		verbDocs = docs
	})
	return verbDocs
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
