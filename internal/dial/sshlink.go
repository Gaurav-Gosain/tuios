package dial

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// SSHConfig is how a device reaches a computer over SSH.
type SSHConfig struct {
	// Addr is host or host:port. The link tries it first.
	Addr string
	// Addrs are more addresses of the same computer. The link tries the one
	// that worked last first, then the others after a short wait each. The
	// host key check is the same on all of them.
	Addrs []string
	// User is the account on the computer.
	User string
	// Command is the tuios binary on the computer. Empty finds it as the
	// desktop's links do: on the PATH, at the install paths, or through the
	// login shell.
	Command string
	// Device is the name the device gives itself on the link.
	Device string
	// Key signs in (LoadKey).
	Key ssh.Signer
	// HostKey pins the computer's host key, as one authorized_keys line,
	// such as the key a pairing code carries. Empty trusts the first key
	// seen and pins it in KnownHostFile.
	HostKey string
	// KnownHostFile keeps the pinned host key when HostKey is empty.
	KnownHostFile string
	// ClientVersion is the app's version, for the computer's log.
	ClientVersion string
	// Log, when set, receives the link's log lines.
	Log func(format string, args ...any)
}

// SSHLink is a Transport over the tuios host link: the desktop daemon's link
// layer (internal/federation), run in the app, with an SSH client in Go in
// place of the ssh binary that phones do not have. The computer runs
// "tuios stdio-proxy", which a pairing forces for the device's key.
type SSHLink struct{ hostLink }

// Addr is the address of the last connection, or "" when the last attempt
// failed.
func (t *SSHLink) Addr() string {
	addr, _ := t.way.last()
	return addr
}

// Err is why the last attempt to connect failed, or nil. It joins one
// AddrError for each address.
func (t *SSHLink) Err() error {
	_, err := t.way.last()
	return err
}

// NewSSHLink starts the link. It connects in the background and dials
// again after a loss; Open waits for it.
func NewSSHLink(cfg SSHConfig) (*SSHLink, error) {
	if cfg.Key == nil {
		return nil, errors.New("no key to sign in with")
	}
	if cfg.HostKey == "" && cfg.KnownHostFile == "" {
		return nil, errors.New("no host key to check the computer against")
	}
	w := &way{}
	for _, a := range First(cfg.Addr, cfg.Addrs) {
		if _, _, err := net.SplitHostPort(a); err != nil {
			a = net.JoinHostPort(a, "22")
		}
		w.addrs = append(w.addrs, a)
	}
	logf := cfg.Log
	if logf == nil {
		logf = func(format string, args ...any) { log.Printf("link: "+format, args...) }
	}
	l, err := startLink(federation.Host{Addr: cfg.Addr, Command: cfg.Command}, w, federation.Options{
		Dial:          sshDialer(cfg, w),
		ClientVersion: cfg.ClientVersion,
		Self:          cfg.Device,
		Log:           logf,
	})
	if err != nil {
		return nil, err
	}
	return &SSHLink{l}, nil
}

// Open opens a stream of the link to the computer's daemon.
func (t *SSHLink) Open(ctx context.Context, opts daemonclient.OpenOptions) (net.Conn, error) {
	return t.open(ctx, opts)
}

// Status reports the link's state.
func (t *SSHLink) Status() daemonclient.TransportStatus {
	return t.status()
}

// Caps of an SSH link: the person's connections, over a network.
func (t *SSHLink) Caps() daemonclient.Caps {
	return daemonclient.CapHuman | daemonclient.CapRemote
}

// Retry makes a link that is down dial again now instead of at the end of
// its backoff, and makes a link that seems up check itself with a ping. The
// app calls it when it comes back to the screen, as Android can end the
// sockets of an app in the background.
func (t *SSHLink) Retry() { t.mgr.Retry(linkHostName) }

// Close ends the link and its streams.
func (t *SSHLink) Close() error {
	return t.stop()
}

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

func signIn(ctx context.Context, cfg *SSHConfig, addr string) (*ssh.Client, error) {
	d := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
	nc, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	check := pinHostKey(cfg.KnownHostFile)
	if cfg.HostKey != "" {
		check, err = fixedHostKey(cfg.HostKey)
		if err != nil {
			_ = nc.Close()
			return nil, err
		}
	}
	conf := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(cfg.Key)},
		HostKeyCallback: check,
		Timeout:         10 * time.Second,
	}
	stop := context.AfterFunc(ctx, func() { _ = nc.Close() })
	cc, chans, reqs, err := ssh.NewClientConn(nc, addr, conf)
	if !stop() && err == nil {
		_ = cc.Close()
		err = ctx.Err()
	}
	if err != nil {
		_ = nc.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, err
	}
	return ssh.NewClient(cc, chans, reqs), nil
}

func sshDialer(cfg SSHConfig, w *way) federation.Dialer {
	return func(ctx context.Context, h federation.Host) (federation.Transport, error) {
		client, addr, err := Race(ctx, w.order(), Stagger,
			func(ctx context.Context, addr string) (*ssh.Client, error) { return signIn(ctx, &cfg, addr) },
			func(c *ssh.Client) { _ = c.Close() })
		w.note(addr, err)
		if err != nil {
			return nil, err
		}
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

// ErrHostKeyChanged says the computer shows another host key than the one
// the device pinned.
// Its text holds the words of OpenSSH's own warning, so the link reports
// the failure as a changed host key.
var ErrHostKeyChanged = errors.New("remote host identification has changed: the computer's host key is not the one this device pinned")

func fixedHostKey(line string) (ssh.HostKeyCallback, error) {
	want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return nil, errfmt.Errorf("the pinned host key does not parse: %w", err)
	}
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if !bytes.Equal(key.Marshal(), want.Marshal()) {
			return ErrHostKeyChanged
		}
		return nil
	}, nil
}

func pinHostKey(path string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
		old, err := os.ReadFile(path)
		if err == nil {
			if strings.TrimSpace(string(old)) != line {
				return ErrHostKeyChanged
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.WriteFile(path, []byte(line+"\n"), 0o600)
	}
}

// KeyStore keeps the private key of a device, in PEM. Load returns
// os.ErrNotExist only when the store holds no key: LoadKeyFrom then makes a
// new one, and every machine that knows the old one refuses the device.
type KeyStore interface {
	Load() ([]byte, error)
	Save(pem []byte) error
}

// KeyFile is a KeyStore in one file that only its owner can read.
type KeyFile string

// Load reads the file.
func (f KeyFile) Load() ([]byte, error) { return os.ReadFile(string(f)) }

// Save writes the file.
func (f KeyFile) Save(pem []byte) error { return os.WriteFile(string(f), pem, 0o600) }

// LoadKey is LoadKeyFrom with the file dir/id_ed25519.
func LoadKey(dir, comment string) (ssh.Signer, string, error) {
	return LoadKeyFrom(KeyFile(filepath.Join(dir, "id_ed25519")), comment)
}

// LoadKeyFrom reads the device's key from store, or makes one there on
// first use. It returns the signer and the public key as one
// authorized_keys line with comment as its comment.
func LoadKeyFrom(store KeyStore, comment string) (ssh.Signer, string, error) {
	data, err := store.Load()
	if errors.Is(err, os.ErrNotExist) {
		_, priv, gerr := ed25519.GenerateKey(rand.Reader)
		if gerr != nil {
			return nil, "", gerr
		}
		block, merr := ssh.MarshalPrivateKey(priv, comment)
		if merr != nil {
			return nil, "", merr
		}
		data = pem.EncodeToMemory(block)
		if err := store.Save(data); err != nil {
			return nil, "", err
		}
	} else if err != nil {
		return nil, "", err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, "", err
	}
	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " " + comment
	return signer, pub, nil
}
