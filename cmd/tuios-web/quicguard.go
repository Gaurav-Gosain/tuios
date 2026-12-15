package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/sip"
)

const (
	quicMinInitial = 1200
	quicMaxConnID  = 20
	reservedQUIC   = 0x1a2a3a4a
)

func (a *webAccess) holdWebTransport(cfg sip.Config) (io.Closer, error) {
	if a.password == "" {
		return nil, nil
	}
	port := 7682
	if p, err := strconv.Atoi(cfg.Port); err == nil {
		port = p + 1
	}
	host, err := quicBindHost(cfg.Host)
	if err != nil {
		return nil, err
	}
	pc, err := net.ListenPacket("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	go refuseQUIC(pc)
	return pc, nil
}

func quicBindHost(host string) (string, error) {
	if host == "" {
		host = "localhost"
	}
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return a.String(), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "", fmt.Errorf("the host %s has no address", host)
	}
	for _, a := range found {
		if a = a.WithZone("").Unmap(); a.Is4() {
			return a.String(), nil
		}
	}
	return found[0].WithZone("").Unmap().String(), nil
}

func refuseQUIC(pc net.PacketConn) {
	buf := make([]byte, 2048)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("tuios-web: QUIC port: %v", err)
			}
			return
		}
		if reply := versionNegotiation(buf[:n]); reply != nil {
			_, _ = pc.WriteTo(reply, from)
		}
	}
}

func versionNegotiation(p []byte) []byte {
	if len(p) < quicMinInitial || p[0]&0x80 == 0 {
		return nil
	}
	if p[1]|p[2]|p[3]|p[4] == 0 {
		return nil
	}
	at := 5
	dl := int(p[at])
	if dl > quicMaxConnID || at+1+dl >= len(p) {
		return nil
	}
	dcid := p[at+1 : at+1+dl]
	at += 1 + dl
	sl := int(p[at])
	if sl > quicMaxConnID || at+1+sl > len(p) {
		return nil
	}
	scid := p[at+1 : at+1+sl]
	var first [1]byte
	_, _ = rand.Read(first[:])
	out := make([]byte, 0, 7+dl+sl+4)
	out = append(out, 0x80|first[0], 0, 0, 0, 0)
	out = append(out, byte(sl))
	out = append(out, scid...)
	out = append(out, byte(dl))
	out = append(out, dcid...)
	return append(out, reservedQUIC>>24, reservedQUIC>>16&0xff, reservedQUIC>>8&0xff, reservedQUIC&0xff)
}
