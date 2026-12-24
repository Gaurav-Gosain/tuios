//go:build mygo0

package phone

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type lostTransport struct{}

func (lostTransport) Status() dc.TransportStatus { return dc.TransportStatus{} }
func (lostTransport) Caps() dc.Caps              { return dc.CapHuman }
func (lostTransport) Close() error               { return nil }
func (lostTransport) Open(context.Context, dc.OpenOptions) (net.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		r := bufio.NewReader(server)
		for id := 1; ; id++ {
			line, err := r.ReadString('\n')
			if err != nil || strings.Contains(line, "respond") {
				return
			}
			fmt.Fprintf(server, "{\"id\":%d,\"result\":{\"protocol\":1,\"human_nonce\":\"n\"}}\n", id)
		}
	}()
	return client, nil
}
