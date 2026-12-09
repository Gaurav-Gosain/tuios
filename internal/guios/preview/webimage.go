package preview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	webImageMax   = 2 << 20
	webImageAge   = 7 * 24 * time.Hour
	webImagesKept = 400
)

var webClient = &http.Client{Timeout: 10 * time.Second}

// ErrNotPicture tells that a web address gave something other than a picture.
var ErrNotPicture = errors.New("the address does not give a picture")

// FetchImage returns the path of the cached copy of the picture at an
// https address, and whether it is an SVG. It fetches the picture when the
// cache has no fresh copy. It sends no cookies and no referrer.
func FetchImage(ctx context.Context, url, dir string) (path string, svg bool, err error) {
	if !strings.HasPrefix(url, "https://") {
		return "", false, errors.New("only https pictures load")
	}
	sum := sha256.Sum256([]byte(url))
	base := filepath.Join(dir, hex.EncodeToString(sum[:16]))
	for _, ext := range []string{".svg", ".img"} {
		if fi, err := os.Stat(base + ext); err == nil && time.Since(fi.ModTime()) < webImageAge {
			return base + ext, ext == ".svg", nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", "guios")
	req.Header.Set("Accept", "image/*")
	resp, err := webClient.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, errors.New(resp.Status)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "image/") {
		return "", false, ErrNotPicture
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, webImageMax+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > webImageMax {
		return "", false, ErrTooLarge
	}
	svg = strings.Contains(ct, "svg")
	path = base + ".img"
	if svg {
		path = base + ".svg"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	tmp, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return "", false, err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return "", false, errors.Join(werr, cerr)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return "", false, err
	}
	pruneWebImages(dir)
	return path, svg, nil
}

func pruneWebImages(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) <= webImagesKept {
		return
	}
	type aged struct {
		name string
		at   time.Time
	}
	var all []aged
	for _, e := range ents {
		if fi, err := e.Info(); err == nil {
			all = append(all, aged{e.Name(), fi.ModTime()})
		}
	}
	slices.SortFunc(all, func(a, b aged) int { return a.at.Compare(b.at) })
	for _, f := range all[:len(all)-webImagesKept/2] {
		os.Remove(filepath.Join(dir, f.name))
	}
}
