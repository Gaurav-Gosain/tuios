package editor

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	_ "embed"
	"io"
	"io/fs"
	"sync"
)

//go:generate go run gen_assets.go

//go:embed assets.tar.bz2
var assetsArchive []byte

var (
	assetsOnce sync.Once
	assetsMap  map[string][]byte
)

func loadAssets() map[string][]byte {
	assetsOnce.Do(func() {
		tr := tar.NewReader(bzip2.NewReader(bytes.NewReader(assetsArchive)))
		m := map[string][]byte{}
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				panic("editor: embedded assets: " + err.Error())
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				panic("editor: embedded assets: " + h.Name + ": " + err.Error())
			}
			m[h.Name] = data
		}
		assetsMap = m
	})
	return assetsMap
}

func readEditorAsset(name string) ([]byte, error) {
	data, ok := loadAssets()[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return data, nil
}
