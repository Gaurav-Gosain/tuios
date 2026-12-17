package vt

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// KittyFileReadError is the one answer to every failure to read an image
// file: a missing file, one that is not a regular file of this user, one in a
// place no image may be read from, a bad path, or a read that ran out of
// time. The kitty graphics protocol asks for a single identical answer since
// 2026-09-14, so that a program on a remote host or in a sandbox cannot use
// the answers to learn about files it cannot read. The real reason goes to
// the debug log.
const KittyFileReadError = "EBADF:Failed to read image file"

func kittyUploadFileError(medium KittyGraphicsMedium, path string) string {
	if why := kittyUploadFileReason(medium, path); why != "" {
		if l := debugLogger(); l != nil {
			l.Printf("kitty graphics: refused a file upload: %s", why)
		}
		return KittyFileReadError
	}
	return ""
}

func kittyUploadFileReason(medium KittyGraphicsMedium, path string) string {
	if path == "" || !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "the file path is not an absolute path"
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return err.Error()
	}
	if KittySensitivePath(resolved) {
		return "the file is in a place no image may be read from"
	}
	if medium == KittyMediumTempFile &&
		(!strings.Contains(filepath.Base(resolved), KittyTempMarker) || !KittyInTempDir(resolved)) {
		return "a temporary file must be in a temporary directory and name tty-graphics-protocol"
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return err.Error()
	}
	if !info.Mode().IsRegular() {
		return "the file is not a regular file"
	}
	if err := kittyOpenRegular(resolved, info); err != nil {
		return err.Error()
	}
	return ""
}

func kittyShmQueryReason(name string) string {
	base := strings.TrimPrefix(name, "/")
	if base == "" || base == "." || base == ".." || strings.ContainsRune(base, '/') || strings.ContainsRune(base, 0) {
		return "the shared memory name is not one name"
	}
	if runtime.GOOS != "linux" {
		return ""
	}
	info, err := os.Lstat("/dev/shm/" + base)
	if err != nil {
		return err.Error()
	}
	if !info.Mode().IsRegular() {
		return "the shared memory object is not a regular file"
	}
	return ""
}

// KittyQueryError is the answer a kitty graphics query (a=q) gets when it
// cannot succeed, or "" when it can. A query names the format and the medium
// a program means to use, and kitty answers it by trying them: an unknown
// format is an error, and a file medium must name a file tuios would read.
// The file is looked at, never read, and every failure is KittyFileReadError.
// A look that hangs, on a dead mount for one, is a failure after the same
// time an upload's check gets.
func KittyQueryError(cmd *KittyCommand) string {
	switch cmd.Format {
	case KittyFormatRGB, KittyFormatRGBA, KittyFormatPNG:
	default:
		return "EINVAL:Unknown image format"
	}
	var check func() string
	switch cmd.Medium {
	case KittyMediumFile, KittyMediumTempFile:
		check = func() string { return kittyQueryFileCheck(cmd.Medium, cmd.FilePath) }
	case KittyMediumSharedMemory:
		check = func() string {
			if why := kittyShmQueryReason(cmd.FilePath); why != "" {
				return KittyFileReadError
			}
			return ""
		}
	default:
		return ""
	}
	select {
	case kittyQueryLooks <- struct{}{}:
	default:
		return KittyFileReadError
	}
	done := make(chan string, 1)
	go func() {
		defer func() { <-kittyQueryLooks }()
		done <- check()
	}()
	select {
	case msg := <-done:
		return msg
	case <-time.After(kittyQueryCheckTimeout):
		return KittyFileReadError
	}
}

var (
	kittyQueryLooks        = make(chan struct{}, 1)
	kittyQueryCheckTimeout = 250 * time.Millisecond
)

var kittyQueryFileCheck = kittyUploadFileError

var (
	errKittyNotRegular = errors.New("not a regular file of this user")
	errKittyChanged    = errors.New("not the file that was checked")
)
