package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Icons finds, caches and keeps on disk the favicons of the sites the
// browser panes show. One Icons serves every pane of a window.
type Icons struct {
	dir               string
	c                 *ui.Context
	rev               *ui.Signal[int]
	icons             map[string]*favicon
	sites             map[string]string
	reading, fetching map[string]bool
}

type favicon struct {
	img  ui.ImageSource
	data []byte
	at   time.Time
}

const faviconMaxAge = 7 * 24 * time.Hour

// NewIcons returns the icons kept in dir. "" keeps them in the user's
// cache folder.
func NewIcons(dir string) *Icons {
	if dir == "" {
		dir = faviconDir()
	}
	return &Icons{dir: dir, rev: ui.NewSignal(0), icons: map[string]*favicon{}, sites: map[string]string{},
		reading: map[string]bool{}, fetching: map[string]bool{}}
}

func faviconDir() string {
	if os.Getenv("GUIOS_HOME") == "" {
		if base, err := os.UserCacheDir(); err == nil {
			return filepath.Join(base, proto.Name(), "favicons")
		}
	}
	return filepath.Join(proto.Dir(), "favicons")
}

func siteOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (f *Icons) bind() {
	if f.c == nil {
		f.c = ui.Current()
	}
}

func (f *Icons) post(fn func()) {
	f.c.Post(func() {
		fn()
		f.rev.Set(f.rev.Peek() + 1)
	})
}

// For returns the icon of the page at pageURL, whose page named iconURL,
// or nil while there is none. It is reactive.
func (f *Icons) For(pageURL, iconURL string) ui.ImageSource {
	f.rev.Get()
	if i := f.icons[iconURL]; iconURL != "" && i != nil {
		return i.img
	}
	origin := siteOrigin(pageURL)
	if origin == "" {
		return nil
	}
	if u, ok := f.sites[origin]; ok {
		if i := f.icons[u]; i != nil {
			return i.img
		}
		return nil
	}
	if !f.reading[origin] && f.c != nil {
		f.reading[origin] = true
		dir := f.dir
		go func() {
			u, data, img, at := readFavicon(dir, origin)
			f.post(func() {
				delete(f.reading, origin)
				if _, ok := f.sites[origin]; ok {
					return
				}
				f.sites[origin] = u
				if img != nil && f.icons[u] == nil {
					f.icons[u] = &favicon{img, data, at}
				}
			})
		}()
	}
	return nil
}

// Find asks the page for its icons and calls set with the one it picks.
func (f *Icons) Find(page Page, pageURL string, set func(iconURL string)) {
	if page == nil || siteOrigin(pageURL) == "" || f.c == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		v, err := page.Eval(ctx, faviconScript)
		if err != nil {
			return
		}
		list, _ := v.([]any)
		var urls []string
		for _, u := range list {
			if s, ok := u.(string); ok && s != "" {
				urls = append(urls, s)
			}
		}
		if len(urls) > 0 {
			f.c.Post(func() { f.use(pageURL, urls, set) })
		}
	}()
}

func (f *Icons) use(pageURL string, urls []string, set func(string)) {
	origin := siteOrigin(pageURL)
	for _, u := range urls {
		if i := f.icons[u]; i != nil && time.Since(i.at) < faviconMaxAge {
			set(u)
			if f.sites[origin] != u {
				f.sites[origin] = u
				go writeFavicon(f.dir, origin, u, i.data)
			}
			return
		}
	}
	key := strings.Join(urls, "\n")
	if f.fetching[key] {
		return
	}
	f.fetching[key] = true
	dir := f.dir
	go func() {
		u, data, img := fetchFavicon(urls)
		if img != nil {
			writeFavicon(dir, origin, u, data)
		}
		f.post(func() {
			delete(f.fetching, key)
			if img == nil {
				return
			}
			f.icons[u] = &favicon{img, data, time.Now()}
			f.sites[origin] = u
			set(u)
		})
	}()
}

const faviconScript = `
const out = [];
const links = [...document.querySelectorAll('link[rel~="icon" i], link[rel~="apple-touch-icon" i], link[rel~="apple-touch-icon-precomposed" i]')]
	.filter(l => l.href && !(l.media && !matchMedia(l.media).matches));
const size = l => {
	let best = 0;
	for (const s of (l.getAttribute('sizes') || '').toLowerCase().split(/\s+/)) {
		if (s === 'any') return 1e4;
		const n = parseInt(s, 10);
		if (n > best) best = n;
	}
	return best;
};
const rank = l => {
	const touch = /apple-touch-icon/i.test(l.rel);
	const svg = /svg/i.test(l.type) || /\.svg(\?|#|$)/i.test(l.href);
	const n = size(l);
	if (touch) return [5, n];
	if (n >= 32 && n < 1e4) return [0, n];
	if (n === 0 && !svg) return [1, 0];
	if (svg) return [2, 0];
	return [3, -n];
};
links.map(l => [rank(l), l.href]).sort((a, b) => a[0][0] - b[0][0] || a[0][1] - b[0][1]).forEach(x => out.push(x[1]));
if (location.protocol.startsWith('http')) out.push(location.origin + '/favicon.ico');
return [...new Set(out)];
`

var faviconClient = &http.Client{Timeout: 10 * time.Second}

func fetchFavicon(urls []string) (string, []byte, ui.ImageSource) {
	for _, u := range urls {
		data, err := getFavicon(u)
		if err != nil {
			continue
		}
		if img := decodeFavicon(data); img != nil {
			return u, data, img
		}
	}
	return "", nil, nil
}

const (
	maxFaviconBytes = 1 << 20
	maxFaviconSide  = 1024
)

func getFavicon(u string) ([]byte, error) {
	if rest, ok := strings.CutPrefix(u, "data:"); ok {
		if len(rest) > 2*maxFaviconBytes {
			return nil, errors.New("data URL too long")
		}
		meta, payload, ok := strings.Cut(rest, ",")
		if !ok {
			return nil, errors.New("bad data URL")
		}
		if strings.HasSuffix(meta, ";base64") {
			return base64.StdEncoding.DecodeString(payload)
		}
		s, err := url.PathUnescape(payload)
		return []byte(s), err
	}
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) "+userAgent())
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5")
	res, err := faviconClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxFaviconBytes))
}

func faviconFits(data []byte) bool {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Width > 0 && cfg.Height > 0 &&
		cfg.Width <= maxFaviconSide && cfg.Height <= maxFaviconSide
}

func decodeFavicon(data []byte) ui.ImageSource {
	if img := decodeICO(data); img != nil {
		return ui.NewBitmap(img)
	}
	head := bytes.TrimSpace(data[:min(len(data), 512)])
	if bytes.HasPrefix(head, []byte("<")) && bytes.Contains(data, []byte("<svg")) {
		if s, err := ui.ParseSVG(data); err == nil {
			return s
		}
		return nil
	}
	if !faviconFits(data) {
		return nil
	}
	if b, err := ui.DecodeBitmap(data); err == nil {
		return b
	}
	return nil
}

func decodeICO(data []byte) image.Image {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:]) != 0 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(data[4:]))
	best, bestSize := -1, 0
	better := func(s, than int) bool {
		if than == 0 {
			return true
		}
		if s >= 32 && than >= 32 {
			return s < than
		}
		return s > than
	}
	for i := range n {
		at := 6 + 16*i
		if at+16 > len(data) {
			return nil
		}
		s := int(data[at])
		if s == 0 {
			s = 256
		}
		if better(s, bestSize) {
			best, bestSize = i, s
		}
	}
	if best < 0 {
		return nil
	}
	at := 6 + 16*best
	size := int(binary.LittleEndian.Uint32(data[at+8:]))
	off := int(binary.LittleEndian.Uint32(data[at+12:]))
	if off < 0 || size <= 0 || off+size > len(data) {
		return nil
	}
	pic := data[off : off+size]
	if bytes.HasPrefix(pic, []byte("\x89PNG")) {
		if !faviconFits(pic) {
			return nil
		}
		img, _, err := image.Decode(bytes.NewReader(pic))
		if err != nil {
			return nil
		}
		return img
	}
	return decodeDIB(pic)
}

func decodeDIB(d []byte) image.Image {
	if len(d) < 40 {
		return nil
	}
	hdr := int(binary.LittleEndian.Uint32(d[0:]))
	w := int(int32(binary.LittleEndian.Uint32(d[4:])))
	h := int(int32(binary.LittleEndian.Uint32(d[8:]))) / 2
	bpp := int(binary.LittleEndian.Uint16(d[14:]))
	colors := int(binary.LittleEndian.Uint32(d[32:]))
	if w <= 0 || h <= 0 || w > 512 || h > 512 || hdr < 40 || hdr > len(d) {
		return nil
	}
	var palette []color.NRGBA
	at := hdr
	if bpp <= 8 {
		if colors == 0 {
			colors = 1 << bpp
		}
		if at+4*colors > len(d) {
			return nil
		}
		for i := range colors {
			p := d[at+4*i:]
			palette = append(palette, color.NRGBA{p[2], p[1], p[0], 255})
		}
		at += 4 * colors
	}
	stride := (w*bpp + 31) / 32 * 4
	maskStride := (w + 31) / 32 * 4
	if bpp != 32 && bpp != 24 && bpp != 8 && bpp != 4 && bpp != 1 {
		return nil
	}
	if at+stride*h > len(d) {
		return nil
	}
	mask := at + stride*h
	hasMask := mask+maskStride*h <= len(d)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	alpha := false
	for y := range h {
		row := d[at+(h-1-y)*stride:]
		for x := range w {
			var c color.NRGBA
			switch bpp {
			case 32:
				c = color.NRGBA{row[4*x+2], row[4*x+1], row[4*x], row[4*x+3]}
				alpha = alpha || c.A != 0
			case 24:
				c = color.NRGBA{row[3*x+2], row[3*x+1], row[3*x], 255}
			default:
				bit := x * bpp
				i := int(row[bit/8]>>(8-bpp-bit%8)) & (1<<bpp - 1)
				if i < len(palette) {
					c = palette[i]
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	if (bpp != 32 || !alpha) && hasMask {
		for y := range h {
			row := d[mask+(h-1-y)*maskStride:]
			for x := range w {
				if row[x/8]>>(7-x%8)&1 == 1 {
					img.Pix[img.PixOffset(x, y)+3] = 0
				} else if bpp == 32 {
					img.Pix[img.PixOffset(x, y)+3] = 255
				}
			}
		}
	}
	return img
}

func faviconPath(dir, origin string) string {
	h := sha256.Sum256([]byte(origin))
	return filepath.Join(dir, hex.EncodeToString(h[:12]))
}

func readFavicon(dir, origin string) (string, []byte, ui.ImageSource, time.Time) {
	p := faviconPath(dir, origin)
	data, err := os.ReadFile(p)
	if err != nil {
		return "", nil, nil, time.Time{}
	}
	u, body, ok := bytes.Cut(data, []byte("\n"))
	if !ok {
		return "", nil, nil, time.Time{}
	}
	var at time.Time
	if st, err := os.Stat(p); err == nil {
		at = st.ModTime()
	}
	return string(u), body, decodeFavicon(body), at
}

func writeFavicon(dir, origin, u string, data []byte) {
	if u == "" || strings.Contains(u, "\n") {
		return
	}
	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		err = os.WriteFile(faviconPath(dir, origin), append([]byte(u+"\n"), data...), 0o600)
	}
	if err != nil {
		log.Printf("guios: favicon: %v", err)
	}
}
