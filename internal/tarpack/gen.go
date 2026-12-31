//go:build ignore

// gen.go packs files into a compressed tar archive (.tar.gz or .tar.bz2). Run
// it from a package's go:generate line:
//
//	go run ../tarpack/gen.go OUT.tar.bz2 PATH...
//
// A path may be a pattern such as *.json. A path that is a folder adds every
// file under it. Each file is stored under
// its path relative to the current folder, with forward slashes. The archive
// is deterministic: names in order, no times, no owners, so the same files give
// the same bytes on the same Go version.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func main() {
	if len(os.Args) < 3 {
		log.Fatal("usage: gen.go OUT.tar.{gz,bz2} PATH...")
	}
	var paths []string
	var roots []string
	for _, arg := range os.Args[2:] {
		matches, err := filepath.Glob(arg)
		if err != nil || len(matches) == 0 {
			matches = []string{arg}
		}
		roots = append(roots, matches...)
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				paths = append(paths, filepath.ToSlash(p))
			}
			return nil
		})
		if err != nil {
			log.Fatal(err)
		}
	}
	slices.Sort(paths)

	var rawTar bytes.Buffer
	tw := tar.NewWriter(&rawTar)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			log.Fatal(err)
		}
		hdr := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     p,
			Mode:     0o644,
			Size:     int64(len(data)),
			Format:   tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			log.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			log.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		log.Fatal(err)
	}

	var out []byte
	if strings.HasSuffix(os.Args[1], ".bz2") {
		cmd := exec.Command("bzip2", "-9", "-c")
		cmd.Stdin = &rawTar
		var err error
		out, err = cmd.Output()
		if err != nil {
			log.Fatal(err)
		}
	} else {
		var buf bytes.Buffer
		zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := zw.Write(rawTar.Bytes()); err != nil {
			log.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			log.Fatal(err)
		}
		out = buf.Bytes()
	}
	if err := os.WriteFile(os.Args[1], out, 0o644); err != nil {
		log.Fatal(err)
	}
}
