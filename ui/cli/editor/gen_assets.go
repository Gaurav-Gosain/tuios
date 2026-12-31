//go:build ignore

package main

import (
	"archive/tar"
	"bytes"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

func main() {
	paths := []string{"wish.txt"}
	ideas, err := filepath.Glob(filepath.Join("ideas", "*.tml"))
	if err != nil {
		log.Fatal(err)
	}
	for _, p := range ideas {
		paths = append(paths, filepath.ToSlash(p))
	}
	slices.Sort(paths)

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			log.Fatal(err)
		}
		if err := tw.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg,
			Name:     p,
			Mode:     0o644,
			Size:     int64(len(data)),
			Format:   tar.FormatUSTAR,
		}); err != nil {
			log.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			log.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		log.Fatal(err)
	}
	cmd := exec.Command("bzip2", "-9", "-c")
	cmd.Stdin = &buf
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("assets.tar.bz2", out, 0o644); err != nil {
		log.Fatal(err)
	}
}
