package browser

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func grayZeros(t *testing.T, w, h int) []byte {
	t.Helper()
	chunk := func(b *bytes.Buffer, typ string, data []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(data)))
		b.Write(n[:])
		b.WriteString(typ)
		b.Write(data)
		binary.BigEndian.PutUint32(n[:], crc32.ChecksumIEEE(append([]byte(typ), data...)))
		b.Write(n[:])
	}
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8] = 1
	chunk(&out, "IHDR", ihdr)
	var z bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&z, zlib.BestCompression)
	row := make([]byte, 1+(w+7)/8)
	for range h {
		zw.Write(row)
	}
	zw.Close()
	chunk(&out, "IDAT", z.Bytes())
	chunk(&out, "IEND", nil)
	return out.Bytes()
}

func TestFaviconRefusesHugeImages(t *testing.T) {
	big := grayZeros(t, 4096, 4096)
	if len(big) > 64<<10 {
		t.Fatalf("the test image is %d bytes, want a small file", len(big))
	}
	if decodeFavicon(grayZeros(t, 64, 64)) == nil {
		t.Fatal("a 64x64 icon does not decode")
	}
	for name, data := range map[string][]byte{"png": big, "ico png": ico(big)} {
		if decodeFavicon(data) != nil {
			t.Errorf("%s: a 4096x4096 icon decodes", name)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big.png":
			w.Write(big)
		case "/big.ico":
			w.Write(ico(big))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if _, _, img := fetchFavicon([]string{srv.URL + "/big.png", srv.URL + "/big.ico"}); img != nil {
		t.Error("fetchFavicon decodes a 4096x4096 icon")
	}

	dir := t.TempDir()
	writeFavicon(dir, "https://example.com", "https://example.com/big.png", big)
	if _, _, img, _ := readFavicon(dir, "https://example.com"); img != nil {
		t.Error("readFavicon decodes a 4096x4096 icon")
	}

	long := "data:image/png;base64," + strings.Repeat("A", 4<<20)
	if _, err := getFavicon(long); err == nil {
		t.Error("getFavicon reads a 4 MiB data URL")
	}
	small := "data:image/png;base64," + base64.StdEncoding.EncodeToString(grayZeros(t, 16, 16))
	if _, err := getFavicon(small); err != nil {
		t.Errorf("getFavicon refuses a small data URL: %v", err)
	}
}
