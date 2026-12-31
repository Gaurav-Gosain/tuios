package phone

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"context"
	"encoding/binary"
	"encoding/csv"

	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/page"
	"tuios.dev/ui/imagedecode"
)

const (
	mostDoc     = 8 << 20
	mostFont    = 32 << 20
	mostInside  = 5000
	mostCells   = 200000
	mostColumns = 200
	readTime    = 2 * time.Minute
	zipPart     = 256 << 10
)

var (
	docEnds     = []string{".md", ".markdown", ".mdown", ".mkd", ".mdwn", ".mdx"}
	pageEnds    = []string{".html", ".htm", ".xhtml"}
	tableEnds   = []string{".csv", ".tsv", ".tab"}
	treeEnds    = []string{".json", ".geojson", ".webmanifest", ".har", ".avsc", ".jsonld"}
	fontEnds    = []string{".ttf", ".otf", ".ttc", ".otc"}
	soundEnds   = []string{".mp3", ".m4a", ".aac", ".wav", ".flac", ".ogg", ".opus", ".oga", ".aiff", ".mid"}
	filmEnds    = []string{".mp4", ".m4v", ".mov", ".mkv", ".webm", ".avi", ".3gp", ".mpg", ".mpeg"}
	pictureEnds = []string{".heic", ".heif", ".avif", ".tif", ".tiff", ".ico", ".cur", ".jxl", ".jp2", ".apng", ".jfif"}
	zipEnds     = []string{".zip", ".jar", ".war", ".apk", ".aab", ".ipa", ".whl", ".epub", ".xpi", ".vsix", ".cbz", ".nupkg", ".kmz"}
)

func ends(name string, list []string) bool {
	return slices.Contains(list, strings.ToLower(path.Ext(name)))
}

func (a *App) whole(machine, file string, v files.View, most int64) ([]byte, error) {
	if v.Kind == "text" && !v.Truncated {
		return []byte(v.Text), nil
	}
	ctx, stop := context.WithTimeout(context.Background(), readTime)
	defer stop()
	return a.Hooks.Files.Bytes(ctx, machine, file, most)
}

func (a *App) firstPicture(ctx context.Context, machine string, r fileRow) fileShown {
	const limit = 256 << 10
	if strings.EqualFold(path.Ext(r.Name), ".png") && r.Size > 0 && r.Size <= limit {
		ctx, stop := context.WithTimeout(ctx, readTime)
		defer stop()
		data, err := a.Hooks.Files.Bytes(ctx, machine, r.Path, limit)
		if ctx.Err() != nil {
			return fileShown{problem: a.explain(machine, ctx.Err())}
		}
		if err == nil {
			if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width <= mostPixels && cfg.Height <= mostPixels {
				if picture, err := page.Decode(data); err == nil {
					return fileShown{View: files.View{Kind: "image", Mime: "image/png", Size: int64(len(data)), Width: cfg.Width, Height: cfg.Height, MTime: r.Modified}, picture: picture}
				}
			}
		}
	}
	return a.readFile(machine, r.Path, 1)
}

func (a *App) readMore(machine, file string, v files.View) fileShown {
	out := fileShown{View: v}
	name := path.Base(file)
	read := func(most int64) []byte {
		data, err := a.whole(machine, file, v, most)
		if err != nil && !errors.Is(err, files.ErrTooLarge) {
			out.problem = a.explain(machine, err)
		}
		return data
	}
	switch {
	case v.Kind == "text" && ends(name, docEnds):
		if data := read(mostDoc); data != nil {
			out.doc = page.Markdown(string(data))
		}
	case v.Kind == "text" && ends(name, pageEnds):
		if data := read(mostDoc); data != nil {
			out.doc = page.HTML(string(data))
		}
	case v.Kind == "text" && strings.EqualFold(path.Ext(name), ".ipynb"):
		if data := read(mostPicture); data != nil {
			out.doc, _ = page.Notebook(data)
		}
	case v.Kind == "text" && ends(name, tableEnds):
		if data := read(mostDoc); data != nil {
			out.cells, out.Capped = readCells(data, name)
		}
	case v.Kind == "text" && ends(name, treeEnds):
		if data := read(mostDoc); data != nil {
			out.tree = readTree(data)
		}
	case v.Kind == "svg":
		out.picture, _ = page.Decode([]byte(v.Text))
	case v.Kind == "image" && moving(name) && v.Size <= mostPicture:
		if data := read(mostPicture); data != nil {
			out.picture, _ = page.Decode(data)
		}
	case v.Kind == "pdf" && len(v.Image) == 0:
		out.pdf = v.PDF
	case v.Kind == "binary" && (ends(name, pictureEnds) || moving(name) || strings.HasPrefix(v.Mime, "image/")):
		if data := read(mostPicture); data != nil {
			out.picture = a.oddPicture(data)
		}
	case v.Kind == "binary" && ends(name, fontEnds):
		out.font = read(mostFont)
	case v.Kind == "binary" && ends(name, zipEnds):
		out.Entries, out.Capped = a.readZip(machine, file, v.Size)
	case v.Kind == "binary" && (strings.HasSuffix(name, ".tar.bz2") || strings.HasSuffix(name, ".tbz2")):
		if data := read(mostPicture); data != nil {
			out.Entries, out.Capped = readTar(bzip2.NewReader(bytes.NewReader(data)))
		}
	}
	if !out.picture.Has() && len(v.Image) > 0 {
		out.picture, _ = page.Decode(v.Image)
		if out.picture.Has() {
			out.problem = files.Problem{}
		}
	}
	if v.Kind == "text" && v.Truncated {
		out.next = int64(len(v.Text))
		if text, next, err := a.Hooks.Files.Text(machine, file, 0); err == nil {
			out.Text, out.next = text, next
		}
	}
	return out
}

func moving(name string) bool { return ends(name, []string{".gif", ".png", ".apng", ".webp"}) }

func (a *App) oddPicture(data []byte) page.Picture {
	if p, err := page.Decode(data); err == nil {
		return p
	}
	if m := iconPicture(data); m != nil {
		return stillOf(m)
	}
	if m, _, err := imagedecode.Decode(bytes.NewReader(data)); err == nil {
		return stillOf(m)
	}
	if a.Hooks.DrawPicture != nil {
		if m, err := a.Hooks.DrawPicture(data, mostPixels); err == nil {
			return stillOf(m)
		}
	}
	return page.Picture{}
}

func stillOf(m image.Image) page.Picture {
	var w bytes.Buffer
	if png.Encode(&w, m) != nil {
		return page.Picture{}
	}
	p, _ := page.Decode(w.Bytes())
	return p
}

func iconPicture(data []byte) image.Image {
	if len(data) < 6 || data[0] != 0 || data[1] != 0 || data[2] != 1 && data[2] != 2 || data[3] != 0 {
		return nil
	}
	var best image.Image
	for i := range min(int(binary.LittleEndian.Uint16(data[4:])), 64) {
		at := 6 + i*16
		if at+16 > len(data) {
			break
		}
		size, from := uint64(binary.LittleEndian.Uint32(data[at+8:])), uint64(binary.LittleEndian.Uint32(data[at+12:]))
		if from+size > uint64(len(data)) || size < 40 {
			continue
		}
		part := data[from : from+size]
		m, err := png.Decode(bytes.NewReader(part))
		if err != nil {
			m = iconBitmap(part)
		}
		if m != nil && (best == nil || m.Bounds().Dx() > best.Bounds().Dx()) {
			best = m
		}
	}
	return best
}

func iconBitmap(part []byte) image.Image {
	head, bits := binary.LittleEndian.Uint32(part), binary.LittleEndian.Uint16(part[14:])
	if head != 40 {
		return nil
	}
	colors := binary.LittleEndian.Uint32(part[32:])
	if colors == 0 && bits <= 8 {
		colors = 1 << bits
	}
	if colors > 256 {
		return nil
	}
	file := make([]byte, 14, 14+len(part))
	copy(file, "BM")
	binary.LittleEndian.PutUint32(file[2:], uint32(14+len(part)))
	binary.LittleEndian.PutUint32(file[10:], 14+head+4*colors)
	file = append(file, part...)
	binary.LittleEndian.PutUint32(file[14+8:], binary.LittleEndian.Uint32(part[8:])/2)
	m, err := bmp.Decode(bytes.NewReader(file))
	if err != nil {
		return nil
	}
	return m
}

func readCells(data []byte, name string) ([][]string, bool) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord, r.LazyQuotes, r.Comma = -1, true, ','
	first, _, _ := bytes.Cut(data, []byte("\n"))
	if !strings.EqualFold(path.Ext(name), ".csv") {
		r.Comma = '\t'
	} else if most := bytes.Count(first, []byte(",")); most == 0 {
		for _, c := range ";\t|" {
			if n := bytes.Count(first, []byte(string(c))); n > most {
				r.Comma, most = c, n
			}
		}
	}
	var out [][]string
	n, capped := 0, false
	for {
		row, err := r.Read()
		if err != nil {
			return out, capped || !errors.Is(err, io.EOF)
		}
		if len(row) > mostColumns {
			capped = true
			row = slices.Clone(row[:mostColumns])
		}
		if n+len(row) > mostCells {
			return out, true
		}
		n += len(row)
		out = append(out, row)
	}
}

type treeNode struct {
	key    string
	keyed  bool
	kind   byte
	text   string
	kids   []*treeNode
	parent *treeNode
}

func readTree(data []byte) *treeNode {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	d.UseNumber()
	n, err := treeValue(d, nil, 0)
	if err != nil {
		return nil
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil
	}
	return n
}

var errDeep = errors.New("too deep")

func treeValue(d *json.Decoder, parent *treeNode, deep int) (*treeNode, error) {
	if deep > 200 {
		return nil, errDeep
	}
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	n := &treeNode{parent: parent}
	switch v := t.(type) {
	case json.Delim:
		n.kind = byte(v)
		for d.More() {
			key, keyed := "", v == '{'
			if keyed {
				k, err := d.Token()
				if err != nil {
					return nil, err
				}
				key, _ = k.(string)
			} else {
				key = strconv.Itoa(len(n.kids))
			}
			kid, err := treeValue(d, n, deep+1)
			if err != nil {
				return nil, err
			}
			kid.key, kid.keyed = key, keyed
			n.kids = append(n.kids, kid)
		}
		_, err = d.Token()
	case string:
		n.kind, n.text = '"', v
	case json.Number:
		n.kind, n.text = '0', v.String()
	case bool:
		n.kind, n.text = 'b', strconv.FormatBool(v)
	default:
		n.kind, n.text = 'n', "null"
	}
	return n, err
}

func (n *treeNode) where() string {
	out := ""
	for ; n.parent != nil; n = n.parent {
		if n.keyed {
			out = "." + n.key + out
		} else {
			out = "[" + n.key + "]" + out
		}
	}
	return out
}

type fileParts struct {
	a             *App
	machine, file string
	size          int64

	mu   sync.Mutex
	kept map[int64][]byte
}

func (f *fileParts) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) && off < f.size {
		at := off / zipPart * zipPart
		f.mu.Lock()
		part, ok := f.kept[at]
		f.mu.Unlock()
		if !ok {
			ctx, stop := context.WithTimeout(context.Background(), readTime)
			got, _, err := f.a.Hooks.Files.Part(ctx, f.machine, f.file, at, zipPart)
			stop()
			if err != nil {
				return n, err
			}
			part = got
			f.mu.Lock()
			if len(f.kept) > 64 {
				clear(f.kept)
			}
			f.kept[at] = part
			f.mu.Unlock()
		}
		if off-at >= int64(len(part)) {
			return n, io.ErrUnexpectedEOF
		}
		k := copy(p[n:], part[off-at:])
		n, off = n+k, off+int64(k)
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (a *App) readZip(machine, file string, size int64) ([]files.Inside, bool) {
	z, err := zip.NewReader(&fileParts{a: a, machine: machine, file: file, size: size, kept: map[int64][]byte{}}, size)
	if err != nil {
		return nil, false
	}
	var out []files.Inside
	for _, f := range z.File {
		if len(out) == mostInside {
			return out, true
		}
		out = append(out, files.Inside{Name: f.Name, Size: int64(f.UncompressedSize64), Dir: f.FileInfo().IsDir()})
	}
	return out, false
}

func readTar(r io.Reader) ([]files.Inside, bool) {
	t := tar.NewReader(io.LimitReader(r, 1<<30))
	var out []files.Inside
	for len(out) < mostInside {
		h, err := t.Next()
		if err != nil {
			return out, !errors.Is(err, io.EOF)
		}
		out = append(out, files.Inside{Name: h.Name, Size: h.Size, Dir: h.Typeflag == tar.TypeDir})
	}
	return out, true
}

func fileKind(name, mime string) string {
	ext := strings.ToLower(path.Ext(name))
	switch {
	case ends(name, soundEnds) || strings.HasPrefix(mime, "audio/"):
		return "Sound"
	case ends(name, filmEnds) || strings.HasPrefix(mime, "video/"):
		return "Video"
	case ends(name, fontEnds) || ext == ".woff" || ext == ".woff2":
		return "Font"
	case strings.HasPrefix(mime, "image/") || ends(name, pictureEnds):
		return "Picture"
	case ext == ".pdf":
		return "PDF"
	case slices.Contains([]string{".zip", ".7z", ".rar", ".gz", ".xz", ".zst", ".bz2", ".tgz", ".tar", ".lz4", ".jar", ".apk", ".whl"}, ext):
		return "Archive"
	case slices.Contains([]string{".doc", ".docx", ".odt", ".rtf", ".pages"}, ext):
		return "Document"
	case slices.Contains([]string{".xls", ".xlsx", ".ods", ".numbers"}, ext):
		return "Spreadsheet"
	case slices.Contains([]string{".ppt", ".pptx", ".odp", ".key"}, ext):
		return "Slides"
	case slices.Contains([]string{".db", ".sqlite", ".sqlite3"}, ext):
		return "Database"
	case slices.Contains([]string{".exe", ".so", ".dll", ".dylib", ".a", ".o", ".wasm", ".class", ".pyc"}, ext):
		return "Program"
	case ext != "" && utf8.RuneCountInString(ext) <= 6:
		return strings.ToUpper(ext[1:]) + " file"
	}
	return "File"
}

func headLines(b []byte) string {
	var w strings.Builder
	for at := 0; at < len(b) && at < 64; at += 8 {
		part := b[at:min(len(b), at+8)]
		text := make([]byte, 0, 8)
		for _, c := range part {
			if c < 0x20 || c > 0x7e {
				c = '.'
			}
			text = append(text, c)
		}
		digits := fmt.Sprintf("%x", part)
		for i := 0; i < 16; i += 2 {
			if i < len(digits) {
				w.WriteString(digits[i:i+2] + " ")
			} else {
				w.WriteString("   ")
			}
		}
		w.WriteString(" " + string(text) + "\n")
	}
	return strings.TrimSuffix(w.String(), "\n")
}
