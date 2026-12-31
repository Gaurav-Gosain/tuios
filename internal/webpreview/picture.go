package webpreview

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

const mostPicture = 16 << 20

type (
	lookupFunc = func(ctx context.Context, host string) ([]netip.Addr, error)
	dialFunc   = func(ctx context.Context, to netip.AddrPort) (net.Conn, error)
)

func dialPublic(ctx context.Context, host string, lookup lookupFunc, dial dialFunc) (net.Conn, error) {
	ips, err := lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	err = errNotPublic
	for _, ip := range ips {
		if ip = ip.Unmap(); !public(ip) || beside(ctx, ip) {
			continue
		}
		var c net.Conn
		if c, err = dial(ctx, netip.AddrPortFrom(ip, 443)); err == nil {
			return c, nil
		}
	}
	return nil, err
}

var pictures = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, to string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(to)
			if err != nil || port != "443" {
				return nil, errNotPublic
			}
			return dialPublic(ctx, host, lookupSite, dialIP)
		},
		ForceAttemptHTTP2:     true,
		MaxConnsPerHost:       4,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		r.Header.Del("Referer")
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return allowed(r.URL)
	},
}

func allowed(u *url.URL) error {
	if u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Port() != "" && u.Port() != "443" {
		return errNotPublic
	}
	return nil
}

// Picture gets a picture that a document of someone else names. It uses https
// to a public address only, sends no cookie and no name of the document, and
// takes 16 MB at most.
func Picture(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if err := allowed(u); err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", "image/svg+xml, image/webp, image/png, image/jpeg, image/gif, image/*;q=0.5")
	r.Header.Set("User-Agent", "Mozilla/5.0")
	got, err := pictures.Do(r)
	if err != nil {
		return nil, err
	}
	defer func() { _ = got.Body.Close() }()
	if got.StatusCode != http.StatusOK {
		return nil, errfmt.Errorf("the site answers %s", got.Status)
	}
	data, err := io.ReadAll(io.LimitReader(got.Body, mostPicture+1))
	if err == nil && len(data) > mostPicture {
		return nil, errors.New("the picture is too large")
	}
	return data, err
}
