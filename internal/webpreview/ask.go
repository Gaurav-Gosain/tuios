package webpreview

import (
	"bufio"
	"context"
	"html"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	askTime = 5 * time.Second
	askSize = 64 << 10
)

var titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title`)

// Ask asks for the first page of the server on port, and reports whether the
// server speaks HTTP and the title of the page. It follows no redirect. An
// error is one of dial's.
func Ask(ctx context.Context, port int, dial func(ctx context.Context) (net.Conn, error)) (web bool, title string, err error) {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	c, err := dial(ctx)
	if err != nil {
		return false, "", err
	}
	defer func() { _ = c.Close() }()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:"+strconv.Itoa(port)+"/", nil)
	if err != nil {
		return false, "", err
	}
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", "tuios-preview")
	req.Close = true
	if req.Write(c) != nil {
		return false, "", nil
	}
	res, err := http.ReadResponse(bufio.NewReader(io.LimitReader(c, 2*askSize)), req)
	if err != nil {
		return false, "", nil
	}
	defer func() { _ = res.Body.Close() }()
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		return true, "", nil
	}
	body, _ := io.ReadAll(io.LimitReader(res.Body, askSize))
	if m := titleTag.FindSubmatch(body); m != nil && utf8.Valid(m[1]) {
		title = strings.TrimSpace(html.UnescapeString(string(m[1])))
	}
	return true, title, nil
}
