//go:build !unix

package vt

import "os"

func kittyOpenRegular(path string, checked os.FileInfo) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errKittyNotRegular
	}
	if !os.SameFile(info, checked) {
		return errKittyChanged
	}
	return nil
}
