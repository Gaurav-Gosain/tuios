// Package tarpack reads the compressed tar archives gen.go writes, for text a
// package embeds and rarely reads. Each archive is unpacked on first use, so a
// program that never reads it pays only for the bytes in the file.
package tarpack

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"io"
)

// Unpack returns every file in the archive, by the name gen.go stored. It
// reads bzip2 and gzip streams, and fails on an archive that is cut short or
// corrupt.
func Unpack(archive []byte) (map[string][]byte, error) {
	var r io.Reader
	if len(archive) >= 3 && archive[0] == 'B' && archive[1] == 'Z' && archive[2] == 'h' {
		r = bzip2.NewReader(bytes.NewReader(archive))
	} else {
		zr, err := gzip.NewReader(bytes.NewReader(archive))
		if err != nil {
			return nil, err
		}
		r = zr
	}
	tr := tar.NewReader(r)
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		files[h.Name] = data
	}
}
