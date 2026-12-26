//go:build ignore

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"slices"
)

type uiLabelsData struct {
	SettingLabels       map[string]string `json:"setting_labels"`
	SettingPlaceholders map[string]string `json:"setting_placeholders"`
	SettingUnset        map[string]string `json:"setting_unset"`
	SettingsUIExcluded  map[string]string `json:"settings_ui_excluded"`
	LearnUnavailable    map[string]string `json:"learn_unavailable"`
}

func putUvarint(buf *bytes.Buffer, tmp *[binary.MaxVarintLen64]byte, v uint64) {
	n := binary.PutUvarint(tmp[:], v)
	buf.Write(tmp[:n])
}

func putStr(buf *bytes.Buffer, tmp *[binary.MaxVarintLen64]byte, s string) {
	putUvarint(buf, tmp, uint64(len(s)))
	buf.WriteString(s)
}

func putMap(buf *bytes.Buffer, tmp *[binary.MaxVarintLen64]byte, m map[string]string) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	putUvarint(buf, tmp, uint64(len(keys)))
	for _, k := range keys {
		putStr(buf, tmp, k)
		putStr(buf, tmp, m[k])
	}
}

func main() {
	raw, err := os.ReadFile("ui_labels.json")
	if err != nil {
		panic(err)
	}
	var d uiLabelsData
	if err := json.Unmarshal(raw, &d); err != nil {
		panic(err)
	}

	var buf bytes.Buffer
	var tmp [binary.MaxVarintLen64]byte
	putMap(&buf, &tmp, d.SettingLabels)
	putMap(&buf, &tmp, d.SettingPlaceholders)
	putMap(&buf, &tmp, d.SettingUnset)
	putMap(&buf, &tmp, d.SettingsUIExcluded)
	putMap(&buf, &tmp, d.LearnUnavailable)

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
	if err := os.WriteFile("ui_labels.bin.gz", gz.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote ui_labels.bin.gz: %d raw -> %d gz bytes\n", buf.Len(), gz.Len())
}
