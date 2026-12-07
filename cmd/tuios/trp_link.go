package main

import (
	"context"
	"errors"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

func init() { federation.RegisterSchemeDialer("tuios", dialTRPLink) }

func dialTRPLink(ctx context.Context, h federation.Host) (federation.Transport, error) {
	t, err := trpclient.ParseURI(h.Addr)
	if err != nil {
		return nil, err
	}
	if t.Session != "" {
		return nil, errfmt.Errorf("the address %s of host %s names a session. A host address over TRP is tuios://HOST[:PORT]", h.Addr, h.Name)
	}
	pin, ok, err := trpclient.LookupPin(t.Addr())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errfmt.Errorf("no pin is kept for the TRP server at %s. Run 'tuios connect --pin SHA256:... tuios://%s' once, with the pin that 'tuios server pin' prints there", t.Addr(), t.Addr())
	}
	client, err := trpclient.Dial(ctx, trpclient.Options{Addr: t.Addr(), Pin: pin, Build: version})
	if err != nil {
		return nil, err
	}
	link, err := client.OpenLink(ctx)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	return &trpLinkTransport{client: client, link: link}, nil
}

type trpLinkTransport struct {
	client *trpclient.Client
	link   *trpclient.Link
	once   sync.Once
	err    error
}

func (t *trpLinkTransport) Read(p []byte) (int, error)  { return t.link.Read(p) }
func (t *trpLinkTransport) Write(p []byte) (int, error) { return t.link.Write(p) }

func (t *trpLinkTransport) Close() error {
	t.once.Do(func() {
		t.err = errors.Join(t.link.Close(), t.client.Close())
	})
	return t.err
}

func (t *trpLinkTransport) Diagnostic() string { return "" }
