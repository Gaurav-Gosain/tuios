package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// linkHostName is the name the link table gives the one computer the phone
// talks to. It never shows: the screen shows the address.
const linkHostName = "computer"

// SSHConfig is how the phone reaches a computer over SSH.
type SSHConfig struct {
	// Addr is host or host:port.
	Addr string
	// User is the account on the computer.
	User string
	// Command is the tuios binary on the computer. Empty finds it as the
	// desktop's links do: on the PATH, at the install paths, or through the
	// login shell.
	Command string
	// Device is the name the phone gives itself on the link.
	Device string
	// Key signs in. It is the phone's own key (see loadKey).
	Key ssh.Signer
	// KnownHost is the file that pins the computer's host key.
	KnownHost string
}

// linkTransport is a Transport over the tuios host link: the desktop
// daemon's link layer (internal/federation), run in the app, with an SSH
// client in Go in place of the ssh binary that phones do not have.
type linkTransport struct {
	mgr *federation.Manager
}

func newLinkTransport(cfg SSHConfig) (*linkTransport, error) {
	table, problems := federation.NewTable([]federation.Host{{Name: linkHostName, Addr: cfg.Addr, Command: cfg.Command}})
	if len(problems) > 0 {
		return nil, problems[0]
	}
	m := federation.New(table, federation.Options{
		Dial:            sshDialer(cfg),
		ClientName:      "tuios-mobile",
		ClientVersion:   appVersion,
		VerbProtocol:    session.VerbProtocolVersion,
		MinVerbProtocol: session.MinVerbProtocolVersion,
		Self:            cfg.Device,
		Log: func(format string, args ...any) {
			log.Printf("link: "+format, args...)
		},
	})
	m.Start(context.Background())
	return &linkTransport{mgr: m}, nil
}

func (t *linkTransport) Open(ctx context.Context, human bool) (net.Conn, error) {
	rw, err := t.mgr.OpenConnectionAs(ctx, linkHostName, federation.StreamOpen{Human: human, Window: true})
	if err != nil {
		return nil, err
	}
	return pipeConn(rw), nil
}

func (t *linkTransport) Status() string {
	r, ok := t.mgr.Report(linkHostName)
	if !ok {
		return "Not started"
	}
	if r.Up() {
		return fmt.Sprintf("Connected, tuios %s, %d ms", r.DaemonVersion, r.RTTMillis)
	}
	if r.Reason != "" {
		return r.Reason
	}
	return string(r.Status)
}

// Detail is what the last failed dial said, as SSH put it, or empty.
func (t *linkTransport) Detail() string {
	r, _ := t.mgr.Report(linkHostName)
	return r.Detail
}

func (t *linkTransport) Close() error {
	t.mgr.Stop()
	return nil
}

// pipeConn gives a link stream the deadlines of a net.Conn, which the verb
// client sets on every call: a stream of the link has none of its own.
func pipeConn(rw io.ReadWriteCloser) net.Conn {
	near, far := net.Pipe()
	go func() {
		_, _ = io.Copy(rw, far)
		_ = rw.Close()
	}()
	go func() {
		_, _ = io.Copy(far, rw)
		_ = far.Close()
	}()
	return near
}

// sshDialer is the link's transport on a phone: an SSH session, made by
// golang.org/x/crypto/ssh, whose command is the tuios proxy on the computer.
func sshDialer(cfg SSHConfig) federation.Dialer {
	return func(ctx context.Context, h federation.Host) (federation.Transport, error) {
		addr := h.Addr
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "22")
		}
		d := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
		nc, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		conf := &ssh.ClientConfig{
			User:            cfg.User,
			Auth:            []ssh.AuthMethod{ssh.PublicKeys(cfg.Key)},
			HostKeyCallback: pinHostKey(cfg.KnownHost),
			Timeout:         10 * time.Second,
		}
		cc, chans, reqs, err := ssh.NewClientConn(nc, addr, conf)
		if err != nil {
			_ = nc.Close()
			return nil, err
		}
		client := ssh.NewClient(cc, chans, reqs)
		s, err := client.NewSession()
		if err != nil {
			_ = client.Close()
			return nil, err
		}
		t := &sshTransport{client: client, s: s}
		if t.in, err = s.StdinPipe(); err != nil {
			_ = client.Close()
			return nil, err
		}
		if t.out, err = s.StdoutPipe(); err != nil {
			_ = client.Close()
			return nil, err
		}
		s.Stderr = &t.diag
		if err := s.Start(h.LinkCommand()); err != nil {
			_ = client.Close()
			return nil, err
		}
		return t, nil
	}
}

type sshTransport struct {
	client *ssh.Client
	s      *ssh.Session
	in     io.WriteCloser
	out    io.Reader
	diag   boundedBuffer
	once   sync.Once
}

func (t *sshTransport) Read(p []byte) (int, error)  { return t.out.Read(p) }
func (t *sshTransport) Write(p []byte) (int, error) { return t.in.Write(p) }

func (t *sshTransport) Close() error {
	t.once.Do(func() {
		_ = t.in.Close()
		_ = t.s.Close()
		_ = t.client.Close()
	})
	return nil
}

func (t *sshTransport) Diagnostic() string { return t.diag.String() }

type boundedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := 4<<10 - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// errHostKeyChanged says the computer shows another key than the one the
// phone pinned the first time.
var errHostKeyChanged = errors.New("the computer's host key is not the one this phone saw before")

// pinHostKey trusts the first host key it sees and pins it in path.
// Pairing (tuios pair) gives the key in its code, which a real app pins
// instead.
func pinHostKey(path string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
		old, err := os.ReadFile(path)
		if err == nil {
			if strings.TrimSpace(string(old)) != line {
				return errHostKeyChanged
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.WriteFile(path, []byte(line+"\n"), 0o600)
	}
}

// loadKey reads the phone's key from dir, or makes one on first use. It
// returns the signer and the public key as one authorized_keys line.
func loadKey(dir string) (ssh.Signer, string, error) {
	path := filepath.Join(dir, "id_ed25519")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		_, priv, gerr := ed25519.GenerateKey(rand.Reader)
		if gerr != nil {
			return nil, "", gerr
		}
		block, merr := ssh.MarshalPrivateKey(priv, "tuios-mobile")
		if merr != nil {
			return nil, "", merr
		}
		data = pem.EncodeToMemory(block)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return nil, "", err
		}
	} else if err != nil {
		return nil, "", err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, "", err
	}
	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " tuios-mobile"
	return signer, pub, nil
}
