//go:build ignore

// gen.go packs files into a compressed tar archive (.tar.gz or .tar.bz2). Run
// it from a package's go:generate line:
//
//	go run ../tarpack/gen.go [-map FROM TO | -flat] OUT.tar.bz2 PATH...
//
// A path may be a pattern such as *.json. A folder adds every file under it.
// Names are relative to the current folder and use forward slashes.
// Use -map to replace the folder prefix FROM with TO in the archive.
// Use -flat to read only matching files and store their base names. A pattern
// can match no files. A matching directory is an error.
// The archive is deterministic: names in order, no times, no owners.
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
	args := os.Args[1:]
	var from, to string
	flat := len(args) >= 3 && args[0] == "-flat"
	if flat {
		args = args[1:]
	} else if len(args) >= 3 && args[0] == "-map" {
		from, to, args = args[1], args[2], args[3:]
	}
	if len(args) < 2 {
		log.Fatal("usage: gen.go [-map FROM TO | -flat] OUT.tar.{gz,bz2} PATH...")
	}
	type file struct{ name, path string }
	var files []file
	add := func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := p
		if from != "" {
			if rel, err := filepath.Rel(from, p); err == nil && filepath.IsLocal(rel) {
				name = filepath.Join(to, rel)
			}
		}
		files = append(files, file{filepath.ToSlash(name), p})
		return nil
	}
	for _, arg := range args[1:] {
		matches, err := filepath.Glob(arg)
		if flat {
			if err != nil {
				log.Fatal(err)
			}
			for _, p := range matches {
				files = append(files, file{filepath.Base(p), p})
			}
			continue
		}
		if err != nil || len(matches) == 0 {
			matches = []string{arg}
		}
		for _, root := range matches {
			if err := filepath.WalkDir(root, add); err != nil {
				log.Fatal(err)
			}
		}
	}
	slices.SortFunc(files, func(a, b file) int { return strings.Compare(a.name, b.name) })

	var rawTar bytes.Buffer
	tw := tar.NewWriter(&rawTar)
	for i, f := range files {
		if i > 0 && files[i-1].name == f.name && filepath.Clean(files[i-1].path) != filepath.Clean(f.path) {
			log.Fatalf("duplicate archive path %q", f.name)
		}
		data, err := os.ReadFile(f.path)
		if err != nil {
			log.Fatal(err)
		}
		hdr := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     f.name,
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
	if strings.HasSuffix(args[0], ".bz2") {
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
	if err := os.WriteFile(args[0], out, 0o644); err != nil {
		log.Fatal(err)
	}
}
