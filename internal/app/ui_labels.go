package app

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

//go:generate go run gen_ui_labels.go

//go:embed ui_labels.bin.gz
var uiLabelsBinGZ []byte

type uiLabelsStore struct {
	settingLabels       map[string]string
	settingPlaceholders map[string]string
	settingUnset        map[string]string
	settingsUIExcluded  map[string]string
	learnUnavailable    map[string]string
}

var (
	uiLabelsOnce sync.Once
	uiLabelsVal  uiLabelsStore
)

func loadUILabels() *uiLabelsStore {
	uiLabelsOnce.Do(func() {
		gz, err := gzip.NewReader(bytes.NewReader(uiLabelsBinGZ))
		if err != nil {
			panic(err)
		}
		raw, err := io.ReadAll(gz)
		_ = gz.Close()
		if err != nil {
			panic(err)
		}
		s := string(raw)
		i := 0
		uvarint := func() int {
			var v uint64
			var sh uint
			for {
				b := s[i]
				i++
				if b < 0x80 {
					return int(v | uint64(b)<<sh)
				}
				v |= uint64(b&0x7f) << sh
				sh += 7
			}
		}
		str := func() string {
			n := uvarint()
			if n == 0 {
				return ""
			}
			v := s[i : i+n]
			i += n
			return v
		}
		readMap := func() map[string]string {
			n := uvarint()
			m := make(map[string]string, n)
			for range n {
				k := str()
				m[k] = str()
			}
			return m
		}
		uiLabelsVal = uiLabelsStore{
			settingLabels:       readMap(),
			settingPlaceholders: readMap(),
			settingUnset:        readMap(),
			settingsUIExcluded:  readMap(),
			learnUnavailable:    readMap(),
		}
		for _, rows := range settingsByGroup {
			for _, row := range rows {
				if row.label != "" {
					uiLabelsVal.settingLabels[row.path] = row.label
				}
			}
		}
		uiLabelsVal.settingUnset["appearance.clock_format"] = config.DefaultClockFormat
	})
	return &uiLabelsVal
}

func settingLabelsMap() map[string]string       { return loadUILabels().settingLabels }
func settingPlaceholdersMap() map[string]string { return loadUILabels().settingPlaceholders }
func settingUnsetMap() map[string]string        { return loadUILabels().settingUnset }
func settingsUIExcludedMap() map[string]string  { return loadUILabels().settingsUIExcluded }
func learnUnavailableMap() map[string]string    { return loadUILabels().learnUnavailable }
