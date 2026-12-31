package main

import (
	"context"
	"fmt"
	"net"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (b *backend) openFiles(changed func()) (*files.Store, error) {
	return files.New(files.Options{
		Dir:     filepath.Join(b.dir, "files"),
		Call:    b.Call,
		Dial:    b.dialFiles,
		Changed: changed,
	})
}

func (b *backend) dialFiles(ctx context.Context, machine string, bulk bool) (net.Conn, error) {
	b.mu.Lock()
	paused := b.paused
	b.mu.Unlock()
	if paused {
		return nil, fmt.Errorf("the app is in the background")
	}
	r, _, err := b.remote(machine)
	if err != nil {
		return nil, err
	}
	transport := r.Transport()
	return transport.Open(ctx, dc.OpenOptions{Bulk: bulk, Human: transport.Caps().Has(dc.CapHuman)})
}
